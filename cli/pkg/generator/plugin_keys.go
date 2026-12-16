package generator

import (
	"bytes"
	"context"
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
}

// PluginKeyPlan is a checked PluginKeyChange, ready to write.
type PluginKeyPlan struct {
	fs     afero.Fs
	root   string
	writes map[string][]byte

	// Keys is every plugin key the host embeds once the plan is written.
	Keys [][]byte
	// Added are the paths the plan writes, relative to the project.
	Added []string
}

// Email is the WKD address the host's plugin keys share.
func (p *PluginKeyPlan) Email() (string, error) {
	return pluginkeys.Email(p.Keys)
}

// PluginKeyFileName is the name a plugin key at src is embedded under.
func PluginKeyFileName(src string) string {
	name := filepath.Base(src)
	if !strings.HasSuffix(name, ".asc") {
		name += ".asc"
	}

	return name
}

// PlanPluginKeys checks change against the keys the project already embeds and
// writes nothing. Every key must be one armored public key, every partner must
// be endorsed by a plugin key, and a file already embedded must match.
func (g *Generator) PlanPluginKeys(change PluginKeyChange) (*PluginKeyPlan, error) {
	plan := &PluginKeyPlan{fs: g.props.FS, root: g.config.Path, writes: map[string][]byte{}}

	existing, err := g.embeddedPluginKeys()
	if err != nil {
		return nil, err
	}

	plan.Keys = existing

	for _, name := range slices.Sorted(maps.Keys(change.Keys)) {
		if err := plan.addKey(name, change.Keys[name]); err != nil {
			return nil, err
		}
	}

	if len(change.Partners) == 0 {
		return plan, nil
	}

	if len(plan.Keys) == 0 {
		return nil, errors.WithHint(errors.Wrap(ErrPluginNoKey, "a partner needs a plugin key to endorse it"),
			"Add the plugin key with --public-key.")
	}

	trusted, err := verify.LoadTrustSet(plan.Keys...)
	if err != nil {
		return nil, errors.Wrap(err, "loading the plugin keys")
	}

	for _, partner := range change.Partners {
		if err := plan.addPartner(trusted, partner); err != nil {
			return nil, err
		}
	}

	return plan, nil
}

func (p *PluginKeyPlan) addKey(name string, key []byte) error {
	if !pluginKeyFileName.MatchString(name) {
		return errors.Wrapf(ErrPluginKeyName, "%q: a key file is named <name>.asc", name)
	}

	if _, err := pluginkeys.Public(key); err != nil {
		return errors.Wrapf(err, "plugin key %s", name)
	}

	added, err := p.stage(path.Join(pluginfeature.TrustKeysDir, name), key)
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
	current, err := afero.ReadFile(p.fs, filepath.Join(p.root, rel))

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

	p.writes[rel] = body

	return true, nil
}

// Write writes the staged files.
func (p *PluginKeyPlan) Write() error {
	for _, rel := range slices.Sorted(maps.Keys(p.writes)) {
		full := filepath.Join(p.root, rel)

		if err := p.fs.MkdirAll(filepath.Dir(full), DefaultDirMode); err != nil {
			return errors.Wrapf(err, "creating %s", filepath.Dir(rel))
		}

		if err := afero.WriteFile(p.fs, full, p.writes[rel], DefaultFileMode); err != nil {
			return errors.Wrapf(err, "writing %s", rel)
		}

		p.Added = append(p.Added, rel)
	}

	return nil
}

// embeddedPluginKeys are the plugin keys in the project's trust-keys
// directory, as the generated accessor embeds them.
func (g *Generator) embeddedPluginKeys() ([][]byte, error) {
	dir := filepath.Join(g.config.Path, pluginfeature.TrustKeysDir)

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

// EnableFeatureWithOptions turns the feature named id on and records options
// for it, in one manifest write.
func (g *Generator) EnableFeatureWithOptions(ctx context.Context, id string, options map[string]string) error {
	return g.editFeatureOption(ctx, func(features []ManifestFeature) ([]ManifestFeature, error) {
		var err error

		for _, option := range slices.Sorted(maps.Keys(options)) {
			if features, err = setFeatureOption(features, id, option, options[option]); err != nil {
				return nil, err
			}
		}

		return upsertOrClearFeature(features, id, true), nil
	})
}

// FeatureOptions are the options of the feature named id as the manifest
// records them, defaults filled in.
func (g *Generator) FeatureOptions(id string) (map[string]string, error) {
	f, err := optionedFeature(id)
	if err != nil {
		return nil, err
	}

	m, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	return optionValues(f, m.Properties.Features), nil
}
