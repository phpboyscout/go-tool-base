package generator

import (
	"bytes"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
	trust "gitlab.com/phpboyscout/go/signing-trust"

	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
)

var (
	// ErrPluginRevocationAuthority is a plugin revocation list or keys site for
	// a project with no rotation authority to verify either (spec 0223 OQ46).
	ErrPluginRevocationAuthority = errors.NewSentinel("gtb.generator.plugin_revocation_authority",
		"the project has no rotation authority to verify a plugin revocation list")
	// ErrPluginRevocationList is a plugin revocation list a release should not
	// carry: not signed by the rotation authority, expired, or adding a key.
	ErrPluginRevocationList = errors.NewSentinel("gtb.generator.plugin_revocation_list",
		"the plugin revocation list is refused")
	// ErrPluginRevocationEpoch is a plugin revocation list no newer than the
	// one the project already embeds.
	ErrPluginRevocationEpoch = errors.NewSentinel("gtb.generator.plugin_revocation_epoch",
		"the plugin revocation list is not newer than the embedded one")
	// ErrPluginRevocationEmbedded is an embedded list and signature that do
	// not make a readable pair, as a crash mid-write leaves them.
	ErrPluginRevocationEmbedded = errors.NewSentinel("gtb.generator.plugin_revocation_embedded",
		"the embedded plugin revocation list cannot be read")
)

const deleteRevocationPairHint = "Delete both plugin revocation files and run gtb enable plugins --revocation-list again."

// PluginRevocationChange is what gtb enable plugins writes to the project's
// plugin revocation directory (spec 0223 D74, D75).
type PluginRevocationChange struct {
	// List and Signature are a revocation list and its minisign signature,
	// both nil to leave the embedded list as it is.
	List, Signature []byte
	// ListName is the list's source, named in a refusal.
	ListName string
	// URL is the keys site to record, nil to leave it as it is.
	URL *string
	// Now is the time the list's expiry is checked against.
	Now time.Time
}

// PluginRevocationPlan is a checked PluginRevocationChange, ready to write.
type PluginRevocationPlan struct {
	files projectFiles
	dir   string

	list, signature, url []byte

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
// by the project's rotation authority, unexpired, add no key, and be newer
// than the list already embedded. A URL must be one the host will fetch.
func (g *Generator) PlanPluginRevocation(change PluginRevocationChange) (*PluginRevocationPlan, error) {
	plan := &PluginRevocationPlan{files: g.files(), dir: filepath.Join(g.config.Path, pluginfeature.RevocationDir)}

	if change.List == nil && change.URL == nil {
		return plan, nil
	}

	authority, err := g.rotationAuthority()
	if err != nil {
		return nil, err
	}

	if change.List != nil {
		if err := plan.planList(authority, change); err != nil {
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

// rotationAuthority is the authority the built tool verifies lists against:
// the rotation directory's top-level *.pub keys, which the root wires only
// while release signing is on.
func (g *Generator) rotationAuthority() (*trust.RotationAuthority, error) {
	refuse := func(why string) error {
		return errors.WithHint(errors.Wrap(ErrPluginRevocationAuthority, why),
			"A plugin host gets its rotation authority by signing its own releases: run gtb enable signing, "+
				"and add the rotation key to "+signingRotationDir+".")
	}

	m, err := g.loadManifest()
	if err != nil {
		return nil, err
	}

	if !m.Properties.Signing.Enabled {
		return nil, refuse("release signing is off")
	}

	files, err := afero.Glob(g.props.FS, filepath.Join(g.config.Path, signingRotationDir, "*.pub"))
	if err != nil {
		return nil, errors.Wrap(err, "listing the rotation keys")
	}

	if len(files) == 0 {
		return nil, refuse(signingRotationDir + " holds no *.pub key")
	}

	keys := make([]string, 0, len(files))

	for _, f := range files {
		b, err := afero.ReadFile(g.props.FS, f)
		if err != nil {
			return nil, errors.Wrapf(err, "reading rotation key %s", f)
		}

		keys = append(keys, string(b))
	}

	authority, err := trust.NewRotationAuthority(keys...)
	if err != nil {
		return nil, errors.Wrap(err, "loading the rotation keys")
	}

	return authority, nil
}

func (p *PluginRevocationPlan) planList(authority *trust.RotationAuthority, change PluginRevocationChange) error {
	refuse := func(err error, format string, args ...any) error {
		return errors.Wrapf(errors.Join(ErrPluginRevocationList, err), "%s: "+format, append([]any{change.ListName}, args...)...)
	}

	m, err := authority.VerifyRotationManifest(change.List, change.Signature)
	if err != nil {
		return refuse(err, "the signature is not the rotation authority's")
	}

	if !change.Now.Before(m.NotAfter) {
		return refuse(nil, "expired at %s", m.NotAfter.Format(time.RFC3339))
	}

	if len(m.Add) > 0 {
		return refuse(nil, "it adds %d key(s), and a plugin revocation list may only revoke", len(m.Add))
	}

	embedded, err := p.embeddedEpoch(authority)
	if err != nil {
		return err
	}

	if m.Epoch <= embedded {
		return errors.Wrapf(ErrPluginRevocationEpoch,
			"the embedded plugin revocation list is at epoch %d; refusing a list at epoch %d, "+
				"because a release must not carry an older list than the one before it", embedded, m.Epoch)
	}

	p.list, p.signature, p.Epoch = change.List, change.Signature, m.Epoch

	return nil
}

// embeddedEpoch is the epoch of the list the project already embeds, zero
// when it embeds none.
func (p *PluginRevocationPlan) embeddedEpoch(authority *trust.RotationAuthority) (uint64, error) {
	list, listErr := afero.ReadFile(p.files.g.props.FS, filepath.Join(p.dir, pluginfeature.RevocationListFile))
	signature, sigErr := afero.ReadFile(p.files.g.props.FS, filepath.Join(p.dir, pluginfeature.RevocationSignatureFile))

	refuse := func(file string, err error) error {
		return errors.WithHint(errors.Wrapf(errors.Join(ErrPluginRevocationEmbedded, err), "%s", path.Join(pluginfeature.RevocationDir, file)),
			deleteRevocationPairHint)
	}

	switch {
	case listErr != nil && sigErr != nil:
		if missing(listErr) && missing(sigErr) {
			return 0, nil
		}

		return 0, refuse(pluginfeature.RevocationListFile, listErr)
	case listErr != nil:
		return 0, refuse(pluginfeature.RevocationListFile, listErr)
	case sigErr != nil:
		return 0, refuse(pluginfeature.RevocationSignatureFile, sigErr)
	}

	m, err := authority.VerifyRotationManifest(list, signature)
	if err != nil {
		return 0, refuse(pluginfeature.RevocationListFile, err)
	}

	return m.Epoch, nil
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

// Write writes the signature before the list, each through a temporary file
// renamed into place, and puts the old signature back if the list cannot be
// written, so the directory never pairs a new signature with the old list.
func (p *PluginRevocationPlan) Write() error {
	if p.list == nil && p.url == nil {
		return nil
	}

	if p.list != nil {
		if err := p.writePair(); err != nil {
			return err
		}
	}

	if p.url != nil {
		if err := p.replace(pluginfeature.RevocationURLFile, p.url); err != nil {
			return err
		}
	}

	return nil
}

func (p *PluginRevocationPlan) writePair() error {
	signaturePath := filepath.Join(p.dir, pluginfeature.RevocationSignatureFile)

	oldSignature, err := afero.ReadFile(p.files.g.props.FS, signaturePath)
	if err != nil && !missing(err) {
		return errors.Wrapf(err, "reading %s", pluginfeature.RevocationSignatureFile)
	}

	if err := p.replace(pluginfeature.RevocationSignatureFile, p.signature); err != nil {
		return err
	}

	if err := p.replace(pluginfeature.RevocationListFile, p.list); err != nil {
		return errors.Join(err, p.restoreSignature(signaturePath, oldSignature))
	}

	return nil
}

func (p *PluginRevocationPlan) restoreSignature(signaturePath string, old []byte) error {
	if old == nil {
		return errors.Wrap(p.files.withdraw(signaturePath), "removing the new signature")
	}

	return errors.Wrap(p.files.supply(signaturePath, old), "restoring the old signature")
}

func (p *PluginRevocationPlan) replace(name string, body []byte) error {
	rel := path.Join(pluginfeature.RevocationDir, name)

	if err := p.files.supply(filepath.Join(p.dir, name), body); err != nil {
		return errors.Wrapf(err, "writing %s", rel)
	}

	p.Added = append(p.Added, rel)

	return nil
}
