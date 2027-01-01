package generator

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/signing-openpgp/verify"

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/pluginkeys"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

var (
	// ErrPluginFileDiffers is a plugin key or partner file the project already
	// embeds with other content. Re-running gtb enable plugins only adds
	// (spec 0223 D72).
	ErrPluginFileDiffers = errors.NewSentinel("gtb.generator.plugin_file_differs",
		"the project already embeds a different file at this path")
	// ErrPluginKeyName is a plugin key or partner name the trust-keys package
	// cannot embed as one.
	ErrPluginKeyName = errors.NewSentinel("gtb.generator.plugin_key_name",
		"invalid plugin key or partner name")
	// ErrPluginNoKey is a host whose key settings need a plugin key it does
	// not have.
	// ErrPluginKeyEmail is a key source that looks the plugin key up over WKD,
	// with plugin keys that share no one email to look it up by.
	ErrPluginKeyEmail = errors.NewSentinel("gtb.generator.plugin_key_email",
		"the plugin keys give no WKD address for this key source")
	ErrPluginNoKey = errors.NewSentinel("gtb.generator.plugin_no_key",
		"the host has no plugin key")
)

var (
	pluginKeyFileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}\.asc$`)
	partnerName       = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
)

// PluginPartnerFiles is a partner key and the plugin key's endorsement of it.
type PluginPartnerFiles struct {
	Name        string
	Key         []byte
	Endorsement []byte
}

// PluginKeyChange is what gtb enable plugins adds to a host's trust-keys
// directory: plugin keys by file name, and partners.
type PluginKeyChange struct {
	Keys     map[string][]byte
	Partners []PluginPartnerFiles
	// KeySource is the host's key source. Any but embedded needs the plugin
	// keys to share one email.
	KeySource string
}

// PluginKeyPlan is a checked PluginKeyChange, ready to write.
type PluginKeyPlan struct {
	files  projectFiles
	root   string
	writes map[string][]byte

	// Keys is every plugin key the host embeds once the plan is written.
	Keys [][]byte
	// Added are the paths the plan writes, relative to the project.
	Added []string
}

func pluginKeyFileNameFor(src string) string {
	name := filepath.Base(src)
	if !strings.HasSuffix(name, ".asc") {
		name += ".asc"
	}

	return name
}

// PluginPartnerName is the name a partner key at src is embedded under.
func PluginPartnerName(src string) string {
	return strings.TrimSuffix(filepath.Base(src), ".asc")
}

// ReadPluginKeys reads plugin key files by the name each is embedded under,
// checking each is one armored public key before anything is written.
func ReadPluginKeys(fs afero.Fs, srcs []string) (map[string][]byte, error) {
	keys := make(map[string][]byte, len(srcs))

	for _, src := range srcs {
		body, err := afero.ReadFile(fs, src)
		if err != nil {
			return nil, errors.Wrapf(err, "reading plugin key %s", src)
		}

		if _, err := pluginkeys.Public(body); err != nil {
			return nil, errors.Wrapf(err, "plugin key %s", src)
		}

		name := pluginKeyFileNameFor(src)
		if _, dup := keys[name]; dup {
			return nil, errors.Wrapf(ErrPluginKeyName, "two plugin keys are both named %s", name)
		}

		keys[name] = body
	}

	return keys, nil
}

// PlanPluginKeys checks change against the keys the project already embeds and
// writes nothing. Every key must be one armored public key, every partner must
// be endorsed by a plugin key, and a file already embedded must match.
func (g *Generator) PlanPluginKeys(change PluginKeyChange) (*PluginKeyPlan, error) {
	return g.planPluginKeys(g.config.Path, change)
}

func (g *Generator) planPluginKeys(root string, change PluginKeyChange) (*PluginKeyPlan, error) {
	plan := &PluginKeyPlan{files: g.files(), root: root, writes: map[string][]byte{}}

	existing, err := g.embeddedPluginKeys(root)
	if err != nil {
		return nil, err
	}

	plan.Keys = existing

	for _, name := range slices.Sorted(maps.Keys(change.Keys)) {
		if err := plan.addKey(name, change.Keys[name]); err != nil {
			return nil, err
		}
	}

	if err := setup.CheckTrustKeys(plan.Keys, nil); err != nil {
		return nil, errors.Wrap(err, "checking the plugin keys")
	}

	if err := checkPluginKeyEmail(change.KeySource, plan.Keys); err != nil {
		return nil, err
	}

	if err := plan.addPartners(change.Partners); err != nil {
		return nil, err
	}

	return plan, nil
}

// addPartners stages each partner, which a plugin key must endorse.
func (p *PluginKeyPlan) addPartners(partners []PluginPartnerFiles) error {
	if len(partners) == 0 {
		return nil
	}

	if len(p.Keys) == 0 {
		return errors.WithHint(errors.Wrap(ErrPluginNoKey, "a partner needs a plugin key to endorse it"),
			"Add the plugin key with --public-key.")
	}

	trusted, err := verify.LoadTrustSet(p.Keys...)
	if err != nil {
		return errors.Wrap(err, "loading the plugin keys")
	}

	for _, partner := range partners {
		if err := p.addPartner(trusted, partner); err != nil {
			return err
		}
	}

	return nil
}

func (p *PluginKeyPlan) addKey(name string, key []byte) error {
	if !pluginKeyFileName.MatchString(name) {
		return errors.Wrapf(ErrPluginKeyName, "%q: a key file is named <name>.asc", name)
	}

	if _, err := pluginkeys.Public(key); err != nil {
		return errors.Wrapf(err, "plugin key %s", name)
	}

	added, err := p.stage(path.Join(pluginfeature.TrustKeysDir, name), key)
	if errors.Is(err, ErrPluginFileDiffers) {
		return errors.Wrap(err, "plugins are already on with another key")
	}

	if err != nil {
		return err
	}

	if added {
		p.Keys = append(p.Keys, key)
	}

	return nil
}

func (p *PluginKeyPlan) addPartner(trusted *verify.TrustSet, partner PluginPartnerFiles) error {
	if !partnerName.MatchString(partner.Name) {
		return errors.Wrapf(ErrPluginKeyName, "partner %q: a name is lower case letters, digits and hyphens", partner.Name)
	}

	if _, err := pluginkeys.Public(partner.Key); err != nil {
		return errors.Wrapf(err, "partner %s", partner.Name)
	}

	if _, err := pluginkeys.Endorsed(trusted, props.PluginPartner(partner)); err != nil {
		return errors.WithHint(err,
			"The endorsement is a detached signature by the plugin key over the partner key's fingerprint.")
	}

	base := path.Join(pluginfeature.TrustKeysDir, "partners", partner.Name+".asc")

	if _, err := p.stage(base, partner.Key); err != nil {
		return err
	}

	_, err := p.stage(base+".endorsement", partner.Endorsement)

	return err
}

// stage records body for rel unless the project already holds it. It reports
// whether the file is new.
func (p *PluginKeyPlan) stage(rel string, body []byte) (bool, error) {
	full := filepath.Join(p.root, rel)

	current, err := afero.ReadFile(p.files.g.props.FS, full)

	switch {
	case err == nil && bytes.Equal(current, body):
		return false, nil
	case err == nil:
		return false, errors.WithHint(errors.Wrap(ErrPluginFileDiffers, rel),
			"Removing or replacing a key is a deliberate edit of the trust-keys directory; gtb only adds.")
	}

	if staged, ok := p.writes[rel]; ok && !bytes.Equal(staged, body) {
		return false, errors.Wrapf(ErrPluginFileDiffers, "%s is given twice with different content", rel)
	}

	if err := p.files.refuseSealed(full); err != nil {
		return false, err
	}

	p.writes[rel] = body

	return true, nil
}

// Write writes the staged files.
func (p *PluginKeyPlan) Write() error {
	for _, rel := range slices.Sorted(maps.Keys(p.writes)) {
		if err := p.files.supply(filepath.Join(p.root, rel), p.writes[rel]); err != nil {
			return err
		}

		p.Added = append(p.Added, rel)
	}

	return nil
}

// embeddedPluginKeys are the plugin keys in the project's trust-keys
// directory, as the generated accessor embeds them.
func (g *Generator) embeddedPluginKeys(root string) ([][]byte, error) {
	dir := filepath.Join(root, pluginfeature.TrustKeysDir)

	matches, err := afero.Glob(g.props.FS, filepath.Join(dir, "*.asc"))
	if err != nil {
		return nil, errors.Wrap(err, "listing the plugin keys")
	}

	slices.Sort(matches)

	keys := make([][]byte, 0, len(matches))

	for _, m := range matches {
		b, err := afero.ReadFile(g.props.FS, m)
		if err != nil {
			return nil, errors.Wrapf(err, "reading %s", m)
		}

		keys = append(keys, b)
	}

	return keys, nil
}

// checkPluginKeyEmail refuses keys a host could never look up: doctor fails
// such a host and it refuses every plugin.
func checkPluginKeyEmail(source string, keys [][]byte) error {
	if len(keys) == 0 || source == "" || source == props.PluginKeySourceDefault {
		return nil
	}

	if _, err := pluginkeys.Email(keys); err != nil {
		return errors.WithHint(errors.Wrapf(ErrPluginKeyEmail, "key source %s: %v", source, err),
			"Mint the plugin keys with one shared email, or keep the key source embedded.")
	}

	return nil
}

// planSkeletonPluginKeys checks the plugin keys a new project is generated
// with against its key source, before a file is written. The plan is empty when
// there are none.
func (g *Generator) planSkeletonPluginKeys(config SkeletonConfig) (*PluginKeyPlan, error) {
	if len(config.PluginKeys) == 0 {
		return &PluginKeyPlan{}, nil
	}

	source, err := featureOptionValue(config.Features, string(pluginfeature.ID), pluginfeature.OptionKeySource)
	if err != nil {
		return nil, err
	}

	return g.planPluginKeys(config.Path, PluginKeyChange{Keys: config.PluginKeys, KeySource: source})
}

// PluginKeyCommands are the sigillum commands that make a plugin key and
// publish it over WKD, for an author whose host has none. gtb links no signing
// backend, so it prints them (spec 0223 D57).
func PluginKeyCommands(tool, backend, keyID, email string) string {
	if backend == "" {
		backend = "aws-kms"
	}

	if keyID == "" {
		keyID = "<key id, ARN or PEM path>"
	}

	return fmt.Sprintf(`Make the plugin key with sigillum, then embed it:

  sigillum keys mint --backend %s --key-id %s \
      --name %q --email %s --output plugin-key.asc
  gtb enable plugins --public-key plugin-key.asc

`, backend, keyID, tool+" plugins", emailOrPlaceholder(email)) + PluginWKDCommand(email)
}

// PluginWKDCommand is the sigillum command that publishes a host's plugin
// keys over WKD, for key source external or both.
func PluginWKDCommand(email string) string {
	return fmt.Sprintf(`For key source external or both, publish the key over WKD:

  sigillum keys wkd --domain <your-domain> --email %s \
      --output ./wkd-staging %s/*.asc

`, emailOrPlaceholder(email), pluginfeature.TrustKeysDir)
}

func emailOrPlaceholder(email string) string {
	if email == "" {
		return "<plugins@your-domain>"
	}

	return email
}
