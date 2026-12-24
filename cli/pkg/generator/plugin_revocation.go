package generator

import (
	"bytes"
	"encoding/json"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	minisign "gitlab.com/phpboyscout/go/signing-minisign"
	"gitlab.com/phpboyscout/go/signing-trust/revocation"

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

var (
	// ErrPluginRevocationAuthority is a project that cannot take a plugin
	// revocation list, keys site or authority: it does not sign its releases, or
	// has no authority key.
	ErrPluginRevocationAuthority = errors.NewSentinel("gtb.generator.plugin_revocation_authority",
		"the project cannot verify a plugin revocation list")
	// ErrPluginRevocationKey is a --revocation-authority that is not one minisign
	// public key.
	ErrPluginRevocationKey = errors.NewSentinel("gtb.generator.plugin_revocation_key",
		"the plugin revocation authority is not a minisign public key")
	// ErrPluginRevocationNewKey is a new authority key with no new list, for a
	// project that may already have revoked something.
	ErrPluginRevocationNewKey = errors.NewSentinel("gtb.generator.plugin_revocation_new_key",
		"a new plugin revocation authority needs a new list")
	// ErrPluginRevocationList is a plugin revocation list a release should not
	// carry: not signed by the revocation authority, for another tool, or leaving
	// out a revoke the embedded list holds.
	ErrPluginRevocationList = errors.NewSentinel("gtb.generator.plugin_revocation_list",
		"the plugin revocation list is refused")
	// ErrPluginRevocationEpoch is a plugin revocation list no newer than the
	// one the project already embeds.
	ErrPluginRevocationEpoch = errors.NewSentinel("gtb.generator.plugin_revocation_epoch",
		"the plugin revocation list is not newer than the embedded one")
	// ErrPluginRevocationEmbedded is an embedded authority, list and signature
	// that do not belong together, as a crash mid-write leaves them.
	ErrPluginRevocationEmbedded = errors.NewSentinel("gtb.generator.plugin_revocation_embedded",
		"the embedded plugin revocation list cannot be read")
)

const restoreRevocationHint = "Restore " + pluginfeature.RevocationDir + "/ from version control, then run gtb enable plugins again."

// PluginRevocationChange is what gtb enable plugins writes to the project's
// plugin revocation directory (spec 0223 D74, D75).
type PluginRevocationChange struct {
	// Authority is the minisign public key file that verifies the tool's lists,
	// nil to keep the embedded one.
	Authority []byte
	// List and Signature are a revocation list and its minisign signature,
	// both nil to leave the embedded list as it is.
	List, Signature []byte
	// ListName is the list's source, named in a refusal.
	ListName string
	// URL is the keys site to record, nil to leave it as it is.
	URL *string
}

func (c PluginRevocationChange) empty() bool {
	return c.Authority == nil && c.List == nil && c.URL == nil
}

// PluginRevocationPlan is a checked PluginRevocationChange, ready to write.
type PluginRevocationPlan struct {
	files projectFiles
	dir   string

	authority, list, signature, url []byte

	// Epoch is the list's epoch, zero when the change embeds none.
	Epoch uint64
	// Added are the paths Write wrote, relative to the project.
	Added []string
}

// ReadPluginRevocationList reads a revocation list and its signature, which
// sits beside it with .minisig added.
func ReadPluginRevocationList(fs afero.Fs, src string) (list, signature []byte, err error) {
	list, err = afero.ReadFile(fs, src)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "reading plugin revocation list %s", src)
	}

	signature, err = afero.ReadFile(fs, src+".minisig")
	if err != nil {
		return nil, nil, errors.Wrapf(err, "reading the signature of plugin revocation list %s", src)
	}

	return list, signature, nil
}

// PlanPluginRevocation checks change and writes nothing. A list must be signed
// by the tool's revocation authority for this tool, be newer than the list
// already embedded and carry all it revokes. A new authority needs a new list,
// checked against the list the old authority signed. A URL must be one the host
// will fetch.
func (g *Generator) PlanPluginRevocation(change PluginRevocationChange) (*PluginRevocationPlan, error) {
	plan := &PluginRevocationPlan{files: g.files(), dir: filepath.Join(g.config.Path, pluginfeature.RevocationDir)}

	if change.empty() {
		return plan, nil
	}

	tool, err := g.signingToolName()
	if err != nil {
		return nil, err
	}

	embedded, err := plan.embeddedAuthority()
	if err != nil {
		return nil, err
	}

	authority, err := plan.planAuthority(embedded, change)
	if err != nil {
		return nil, err
	}

	if change.List != nil {
		if err := plan.planList(tool, embedded, authority, change); err != nil {
			return nil, err
		}
	}

	if change.URL != nil {
		if err := plan.planURL(*change.URL); err != nil {
			return nil, err
		}
	}

	return plan, plan.refuseSealed()
}

// refuseSealed runs once the change is known, so a rule on one file of the pair
// stops both.
func (p *PluginRevocationPlan) refuseSealed() error {
	var names []string

	if p.authority != nil {
		names = append(names, pluginfeature.RevocationAuthorityFile)
	}

	if p.list != nil {
		names = append(names, pluginfeature.RevocationListFile, pluginfeature.RevocationSignatureFile)
	}

	if p.url != nil {
		names = append(names, pluginfeature.RevocationURLFile)
	}

	for _, name := range names {
		if err := p.files.refuseSealed(filepath.Join(p.dir, name)); err != nil {
			return err
		}
	}

	return nil
}

// signingToolName is the project's tool name, refused while the project does
// not sign its own releases.
func (g *Generator) signingToolName() (string, error) {
	m, err := g.loadManifest()
	if err != nil {
		return "", err
	}

	if !m.Properties.Signing.Enabled {
		return "", errors.WithHint(errors.Wrap(ErrPluginRevocationAuthority, "release signing is off"),
			"A tool signs its own releases before it can revoke a plugin: run gtb enable signing first.")
	}

	return m.Properties.Name, nil
}

// embeddedAuthority is the authority key the project already embeds, nil when
// it embeds none.
func (p *PluginRevocationPlan) embeddedAuthority() (*minisign.PublicKey, error) {
	body, err := p.read(pluginfeature.RevocationAuthorityFile)
	if err != nil || body == nil {
		return nil, err
	}

	key, err := minisign.ParsePublicKey(string(body))
	if err != nil {
		return nil, refuseEmbedded(pluginfeature.RevocationAuthorityFile, err)
	}

	return &key, nil
}

// planAuthority is the key that must have signed the change's list: the new one
// when the change gives one, else the embedded one.
func (p *PluginRevocationPlan) planAuthority(embedded *minisign.PublicKey, change PluginRevocationChange) (*minisign.PublicKey, error) {
	if change.Authority == nil {
		if embedded == nil {
			return nil, errors.WithHint(errors.Wrap(ErrPluginRevocationAuthority, "it has no revocation authority"),
				"Give the minisign public key that signs the list with --revocation-authority.")
		}

		return embedded, nil
	}

	key, err := minisign.ParsePublicKey(string(change.Authority))
	if err != nil {
		return nil, errors.Join(ErrPluginRevocationKey, err)
	}

	if embedded != nil && embedded.KeyID == key.KeyID && embedded.Key.Equal(key.Key) {
		return embedded, nil
	}

	if change.List == nil {
		if err := p.refuseWithoutList(); err != nil {
			return nil, err
		}
	}

	p.authority = change.Authority

	return &key, nil
}

// refuseWithoutList refuses a new authority on its own when the project embeds
// a list, or names a keys site whose list it may have no copy of.
func (p *PluginRevocationPlan) refuseWithoutList() error {
	for _, name := range []string{
		pluginfeature.RevocationListFile, pluginfeature.RevocationSignatureFile, pluginfeature.RevocationURLFile,
	} {
		body, err := p.read(name)
		if err != nil {
			return err
		}

		if body != nil {
			return errors.WithHint(
				errors.Wrapf(ErrPluginRevocationNewKey, "the project already has %s", path.Join(pluginfeature.RevocationDir, name)),
				"Give --revocation-list too: a list signed with the new key that repeats everything the last one revoked. "+
					"Without it, users who update forget those revokes.")
		}
	}

	return nil
}

func (p *PluginRevocationPlan) planList(tool string, embeddedKey, key *minisign.PublicKey, change PluginRevocationChange) error {
	refuse := func(err error, format string, args ...any) error {
		return errors.Wrapf(errors.Join(ErrPluginRevocationList, err), "%s: "+format, append([]any{change.ListName}, args...)...)
	}

	list, err := verifyRevocationList(key, tool, change.List, change.Signature)

	switch {
	case errors.Is(err, revocation.ErrWrongTool):
		return refuse(err, "it is not for %s", tool)
	case errors.Is(err, revocation.ErrSignatureInvalid):
		return refuse(err, "the signature is not the revocation authority's")
	case err != nil:
		return refuse(err, "it cannot be read")
	}

	embedded, err := p.embeddedList(embeddedKey)
	if err != nil {
		return err
	}

	if embedded != nil {
		if missing := missingRevokes(embedded, list); len(missing) > 0 {
			return refuse(nil, "it leaves out what the embedded list revokes: %s", strings.Join(missing, ", "))
		}

		if embedded.Tool == list.Tool && list.Epoch <= embedded.Epoch {
			return errors.Wrapf(ErrPluginRevocationEpoch,
				"the embedded plugin revocation list is at epoch %d; refusing a list at epoch %d, "+
					"because a release must not carry an older list than the one before it", embedded.Epoch, list.Epoch)
		}
	}

	p.list, p.signature, p.Epoch = change.List, change.Signature, list.Epoch

	return nil
}

func verifyRevocationList(key *minisign.PublicKey, tool string, list, signature []byte) (*revocation.List, error) {
	authority, err := revocation.NewAuthority(key.Encode())
	if err != nil {
		return nil, err
	}

	return authority.Verify(tool, list, signature)
}

// missingRevokes names every revoke in previous that next leaves out.
func missingRevokes(previous, next *revocation.List) []string {
	held := map[string]bool{}
	for _, name := range revokeNames(next) {
		held[name] = true
	}

	return slices.DeleteFunc(revokeNames(previous), func(name string) bool { return held[name] })
}

func revokeNames(list *revocation.List) []string {
	names := make([]string, 0, len(list.Keys)+len(list.Builds)+len(list.HostVersions))

	for _, k := range list.Keys {
		names = append(names, "key "+k.Fingerprint)
	}

	for _, b := range list.Builds {
		names = append(names, "build "+b.Digest)
	}

	for _, v := range list.HostVersions {
		names = append(names, "version "+v.Version)
	}

	return names
}

// embeddedList is the list the project already embeds, checked against the
// authority embedded with it, and nil when it embeds none. After a rename it
// still names the old tool.
func (p *PluginRevocationPlan) embeddedList(key *minisign.PublicKey) (*revocation.List, error) {
	list, err := p.read(pluginfeature.RevocationListFile)
	if err != nil {
		return nil, err
	}

	signature, err := p.read(pluginfeature.RevocationSignatureFile)
	if err != nil {
		return nil, err
	}

	switch {
	case list == nil && signature == nil:
		return nil, nil
	case list == nil:
		return nil, refuseEmbedded(pluginfeature.RevocationListFile, afero.ErrFileNotFound)
	case signature == nil:
		return nil, refuseEmbedded(pluginfeature.RevocationSignatureFile, afero.ErrFileNotFound)
	case key == nil:
		return nil, refuseEmbedded(pluginfeature.RevocationAuthorityFile, afero.ErrFileNotFound)
	}

	var named struct {
		Tool string `json:"tool"`
	}

	if err := json.Unmarshal(list, &named); err != nil {
		return nil, refuseEmbedded(pluginfeature.RevocationListFile, err)
	}

	verified, err := verifyRevocationList(key, named.Tool, list, signature)
	if err != nil {
		return nil, refuseEmbedded(pluginfeature.RevocationListFile, err)
	}

	return verified, nil
}

func refuseEmbedded(name string, err error) error {
	return errors.WithHint(
		errors.Wrapf(errors.Join(ErrPluginRevocationEmbedded, err), "%s", path.Join(pluginfeature.RevocationDir, name)),
		restoreRevocationHint)
}

// read is the named file in the revocation directory, nil when it is missing.
func (p *PluginRevocationPlan) read(name string) ([]byte, error) {
	body, err := afero.ReadFile(p.files.g.props.FS, filepath.Join(p.dir, name))

	switch {
	case err == nil:
		return append([]byte{}, body...), nil
	case missing(err):
		return nil, nil
	default:
		return nil, refuseEmbedded(name, err)
	}
}

func missing(err error) bool {
	return errors.Is(err, afero.ErrFileNotFound)
}

func (p *PluginRevocationPlan) planURL(raw string) error {
	raw = strings.TrimSpace(raw)

	if err := pluginfeature.CheckRevocationURL(raw); err != nil {
		return err
	}

	want := []byte(raw + "\n")
	rel := path.Join(pluginfeature.RevocationDir, pluginfeature.RevocationURLFile)

	have, err := afero.ReadFile(p.files.g.props.FS, filepath.Join(p.dir, pluginfeature.RevocationURLFile))

	switch {
	case err == nil && bytes.Equal(bytes.TrimSpace(have), []byte(raw)):
		return nil
	case err == nil:
		return errors.WithHintf(errors.Wrapf(ErrPluginFileDiffers, "%s names %s", rel, strings.TrimSpace(string(have))),
			"Delete %s to name another keys site.", rel)
	case !missing(err):
		return errors.Wrapf(err, "reading %s", rel)
	}

	p.url = want

	return nil
}

// Write writes the authority, then the signature, then the list, each through a
// temporary file renamed into place. If one cannot be written it puts the ones
// before it back, so the directory never pairs a list with another's key or
// signature.
func (p *PluginRevocationPlan) Write() error {
	var undo []func() error

	for _, f := range []struct {
		name string
		body []byte
	}{
		{pluginfeature.RevocationAuthorityFile, p.authority},
		{pluginfeature.RevocationSignatureFile, p.signature},
		{pluginfeature.RevocationListFile, p.list},
		{pluginfeature.RevocationURLFile, p.url},
	} {
		if f.body == nil {
			continue
		}

		old, err := p.read(f.name)
		if err != nil {
			return errors.Join(err, putBack(undo))
		}

		if err := p.replace(f.name, f.body); err != nil {
			return errors.Join(err, putBack(undo))
		}

		undo = append(undo, func() error { return p.restore(f.name, old) })
	}

	return nil
}

func putBack(undo []func() error) error {
	var errs []error

	for _, step := range slices.Backward(undo) {
		errs = append(errs, step())
	}

	return errors.Join(errs...)
}

func (p *PluginRevocationPlan) restore(name string, old []byte) error {
	target := filepath.Join(p.dir, name)

	if old == nil {
		return errors.Wrapf(p.files.withdraw(target), "removing the new %s", name)
	}

	return errors.Wrapf(p.files.supply(target, old), "restoring the old %s", name)
}

func (p *PluginRevocationPlan) replace(name string, body []byte) error {
	rel := path.Join(pluginfeature.RevocationDir, name)

	if err := p.files.supply(filepath.Join(p.dir, name), body); err != nil {
		return errors.Wrapf(err, "writing %s", rel)
	}

	p.Added = append(p.Added, rel)

	return nil
}
