package generator

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/dave/jennifer/jen"
	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
)

// signingTrustKeysPath is the generated embed package, relative to the
// project root.
const signingTrustKeysPath = "internal/trustkeys/trustkeys.go"

const signingTrustKeysTestPath = "internal/trustkeys/trustkeys_test.go"

// signingGoPath is the generated enforcement-defaults file, relative to
// the project root. It lives beside the templated root command.
const signingGoPath = "pkg/cmd/root/signing.go"

// signingRootPath is the root command, whose Tool literal carries the Signing field.
const signingRootPath = "pkg/cmd/root/cmd.go"

// ErrSigningFileProtected is a signing change refused because a .gtb/ignore
// rule covers a file the change is written into. Carrying on would record a
// posture the built tool does not have (#261).
var ErrSigningFileProtected = errors.NewSentinel("gtb.generator.signing_file_protected",
	"a .gtb/ignore rule covers a file the signing posture is written into")

// ErrSigningPostureNotKept is a root a .gtb/ignore rule keeps, which would ship
// a weaker signing posture than the manifest asks for (spec 0225 D4).
var ErrSigningPostureNotKept = errors.NewSentinel("gtb.generator.signing_posture_not_kept",
	"a root a .gtb/ignore rule keeps would ship a weaker signing posture than the manifest asks for")

// signingKeysDir is the author-owned key directory, relative to the
// project root. The generator writes only its .gitkeep; the author drops
// minted *.asc files alongside.
const signingKeysDir = "internal/trustkeys/keys"

// signingAuthorityDir is the author-owned directory for keys that anchor trust
// but must never sign a release. Its .gitkeep gives the embed a file to match.
const signingAuthorityDir = "internal/trustkeys/authority"

// signingRotationDir is the author-owned directory for the minisign keys that
// may sign a key-rotation manifest (go-tool-base spec 0101 D19).
const signingRotationDir = "internal/trustkeys/rotation"

// signingKeyDirs are the author-owned key directories. Each gets a .gitkeep so
// it ships in git and its `all:` embed has a file to match.
var signingKeyDirs = []string{signingKeysDir, signingAuthorityDir, signingRotationDir}

// Defaults for the release-signing pipeline, applied when a signing key id
// is recorded so the generated GoReleaser signs block is always complete.
const (
	defaultSigningBackend   = "aws-kms"
	defaultSigningKMSRegion = "eu-west-2"
	defaultSigningPublicKey = "internal/trustkeys/keys/signing-key-v1.asc"
)

// SigningBackends names the backends a generated release pipeline may sign
// with. sigillum does the signing, so these are the backends it links
// (cmd/sigillum/signing.go, sigillum v0.6.0); gtb links none itself.
func SigningBackends() []string {
	return []string{"aws-kms", "local"}
}

// goreleaserAssetRelPath is the generated release config (relative to the
// project root); goreleaserAssetEmbedPath is its source in the embedded
// skeleton FS.
const (
	goreleaserAssetRelPath   = ".goreleaser.yaml"
	goreleaserAssetEmbedPath = "assets/skeleton/.goreleaser.yaml"
)

// ApplySigningDefaults fills the release-pipeline defaults when a signing
// key id has been recorded, so the generated GoReleaser signs block is
// always complete. With no key id the release pipeline is left untouched.
// Exported so the generate command can default at its boundary, keeping the
// persisted manifest and the rendered .goreleaser.yaml consistent — the same
// defaulting EnableSigning applies.
func ApplySigningDefaults(s ManifestSigning) ManifestSigning {
	if s.KeyID == "" {
		return s
	}

	if s.Backend == "" {
		s.Backend = defaultSigningBackend
	}

	if s.Backend == defaultSigningBackend && s.KMSRegion == "" {
		s.KMSRegion = defaultSigningKMSRegion
	}

	if s.PublicKey == "" {
		s.PublicKey = defaultSigningPublicKey
	}

	return s
}

// writeGeneratedGoFile renders a jen file to path under the project root,
// creating parent directories as needed, unless a .gtb/ignore rule covers it.
// It writes every hashless framework file beside the root.
func (g *Generator) writeGeneratedGoFile(relPath string, f *jen.File) error {
	if !g.managedGeneratedFile(relPath) {
		return nil
	}

	return g.renderGeneratedGoFile(relPath, f)
}

// renderGeneratedGoFile is writeGeneratedGoFile for a caller that has already
// consulted the rules.
func (g *Generator) renderGeneratedGoFile(relPath string, f *jen.File) error {
	var rendered bytes.Buffer
	if err := f.Render(&rendered); err != nil {
		return errors.Newf("failed to render %s: %w", relPath, err)
	}

	return g.writeGeneratedBytes(g.config.Path, relPath, rendered.Bytes())
}

// writeGeneratedBytes writes body to relPath under root, creating parent
// directories, and records a replaced file whose content changed.
func (g *Generator) writeGeneratedBytes(root, relPath string, body []byte) error {
	fullPath := filepath.Join(root, relPath)

	if err := g.props.FS.MkdirAll(filepath.Dir(fullPath), DefaultDirMode); err != nil {
		return errors.Newf("failed to create directory %s: %w", filepath.Dir(fullPath), err)
	}

	existing, err := afero.ReadFile(g.props.FS, fullPath)

	switch {
	case err == nil:
		if !bytes.Equal(existing, body) {
			g.conflicts.recordReplaced(relPath)
		}
	case !os.IsNotExist(err):
		return errors.Newf("failed to read %s: %w", relPath, err)
	}

	out, err := g.props.FS.Create(fullPath)
	if err != nil {
		return errors.Newf("failed to create file %s: %w", fullPath, err)
	}

	defer func() { _ = out.Close() }()

	if _, err := out.Write(body); err != nil {
		return errors.Newf("failed to write %s: %w", relPath, err)
	}

	return nil
}

// generatedGoHeader opens every Go file gtb renders.
const generatedGoHeader = "// Code generated by gtb. DO NOT EDIT."

// keepReasonOwnTrustKeysTest is why a hand-written trustkeys_test.go is kept.
const keepReasonOwnTrustKeysTest = keepReasonNotCreatedByGtb +
	": gtb's duplicate trust key test was not added; call setup.CheckTrustKeys(Keys(), AuthorityKeys()) from your own test"

// trustKeysTestHeldByAuthor reports whether the author owns the trust keys
// test: listed in .gtb/ignore, or present without gtb's generated header. The
// file arrived after projects could already hold one of their own (#208).
func (g *Generator) trustKeysTestHeldByAuthor(root string) (bool, error) {
	if LoadIgnoreRules(g.props.FS, root).IsIgnored(signingTrustKeysTestPath) {
		return true, nil
	}

	existing, err := afero.ReadFile(g.props.FS, filepath.Join(root, signingTrustKeysTestPath))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}

	if err != nil {
		return false, errors.Wrapf(err, "reading %s", signingTrustKeysTestPath)
	}

	if strings.HasPrefix(string(existing), generatedGoHeader) {
		return false, nil
	}

	g.conflicts.recordKeep(signingTrustKeysTestPath, keepReasonOwnTrustKeysTest)

	return true, nil
}

func (g *Generator) writeTrustKeysTestUnlessHeld() error {
	held, err := g.trustKeysTestHeldByAuthor(g.config.Path)
	if err != nil || held {
		return err
	}

	return g.writeGeneratedGoFile(signingTrustKeysTestPath, templates.SkeletonTrustKeysTest())
}

// syncSigningFiles brings the signing-owned files into line with the
// manifest's signing posture. When signing is enabled it writes the
// internal/trustkeys package and the .gitkeep in each key directory. Either
// way it removes a signing.go an older gtb generated, whose baseline the root
// now carries (spec 0225 D4). It never deletes the internal/trustkeys
// directory or any author-added *.asc keys (the generator never deletes
// author content).
//
// It does NOT re-render pkg/cmd/root/cmd.go — that file carries the
// Signing: field and is the caller's responsibility (full regenerate
// re-renders it via regenerateRootCommand; the enable/disable commands
// call regenerateRootCommand directly).
func (g *Generator) syncSigningFiles(m Manifest) error {
	if !m.Properties.Signing.Enabled {
		return g.removeGeneratedSigningGo()
	}

	if err := g.writeGeneratedGoFile(signingTrustKeysPath, templates.SkeletonTrustKeys()); err != nil {
		return err
	}

	if err := g.writeTrustKeysTestUnlessHeld(); err != nil {
		return err
	}

	if err := g.writeSigningKeyDirs(g.config.Path); err != nil {
		return err
	}

	return g.removeGeneratedSigningGo()
}

// hintRequireSignature reminds the author that a signing-enabled tool still
// installs unsigned updates. require_signature is held back for the first
// signed release (spec 0197 D5), and nothing else prompts the flip (#278).
func (g *Generator) hintRequireSignature(signing ManifestSigning) {
	if !signing.Enabled || signing.RequireSignature {
		return
	}

	g.props.Logger.Warn("signing is enabled but require_signature is off, so the tool installs an update that " +
		"carries no signature. Once a signed release has shipped, run " +
		"`gtb enable signing --require-signature`.")
}

// removeGeneratedSigningGo deletes the pkg/cmd/root/signing.go an older gtb
// generated, if present. It deliberately leaves internal/trustkeys and any author
// *.asc keys in place.
func (g *Generator) removeGeneratedSigningGo() error {
	fullPath := filepath.Join(g.config.Path, signingGoPath)

	if exists, _ := afero.Exists(g.props.FS, fullPath); !exists {
		return nil
	}

	return g.removeGeneratedFile(signingGoPath)
}

// CurrentSigning returns the project's current manifest signing block, so a
// caller (e.g. `gtb enable signing`) can merge flag overrides onto the
// existing posture rather than replacing it. A project that has never enabled
// signing returns the zero ManifestSigning.
func (g *Generator) CurrentSigning() (ManifestSigning, error) {
	if err := g.verifyProject(); err != nil {
		return ManifestSigning{}, err
	}

	m, err := g.loadManifest()
	if err != nil {
		return ManifestSigning{}, err
	}

	return m.Properties.Signing, nil
}

// EnableSigning sets the manifest signing posture, then selectively
// regenerates only the signing-affected files: it writes the trustkeys
// package, keys/.gitkeep and signing.go, and re-renders the root command
// (pkg/cmd/root/cmd.go) to add the Signing: field. It does not run a full
// regenerate — unrelated files are left untouched.
func (g *Generator) EnableSigning(ctx context.Context, signing ManifestSigning) error {
	signing.Enabled = true
	signing = ApplySigningDefaults(signing)

	// CLI-supplied signing fields are a hard error when invalid — the
	// values are rendered into the CI-executed .goreleaser.yaml.
	if err := validateManifestSigning(&signing); err != nil {
		return err
	}

	if err := g.requireOverlapKeyFile(signing); err != nil {
		return err
	}

	return g.applySigningPosture(ctx, signing)
}

// DisableSigning sets signing.enabled = false in the manifest and
// selectively regenerates: it drops the Signing: field from the root
// command and removes the generated signing.go. It never deletes
// internal/trustkeys or any author-added *.asc.
func (g *Generator) DisableSigning(ctx context.Context) error {
	m, err := g.loadManifest()
	if err != nil {
		return err
	}

	signing := m.Properties.Signing
	signing.Enabled = false

	return g.applySigningPosture(ctx, signing)
}

// applySigningPosture persists the given signing block to the manifest
// and selectively regenerates the signing-affected files plus the root
// command. Shared by EnableSigning and DisableSigning.
func (g *Generator) applySigningPosture(ctx context.Context, signing ManifestSigning) error {
	if err := g.verifyProject(); err != nil {
		return err
	}

	m, err := g.loadManifest()
	if err != nil {
		return err
	}

	before := *m
	m.Properties.Signing = signing

	if err := g.refuseProtectedSigningFiles(before, *m); err != nil {
		return err
	}

	// The shared sync re-renders the root (the Signing: field is added or
	// dropped) and the signing-owned files (spec 0197 D7).
	if err := g.syncDerivedFromManifest(m); err != nil {
		return err
	}

	// Add or remove the GoReleaser signs block in .goreleaser.yaml to match
	// the signing posture. This honours .gtb/ignore, prefers a structure-
	// preserving injection over a whole-file re-render, and degrades to a
	// fail-loud advisory when the file cannot be edited safely — so a
	// customised release config is never clobbered (issue #4). Updates
	// m.Hashes; the writeManifest below persists the signing block and hash.
	if err := g.applyGoreleaserSigns(m); err != nil {
		return err
	}

	g.applySigningCI(m)

	if err := g.writeManifest(m); err != nil {
		return err
	}

	g.reportConflicts()

	// On a real filesystem, tidy modules and format/fix the touched files
	// so the embed import that trustkeys.go introduces (enable) or the
	// dropped signing.go (disable) leaves a building, lint-clean tree.
	if _, ok := g.props.FS.(*afero.OsFs); ok {
		g.runSkeletonPostProcessing(ctx, g.config.Path)
	}

	return nil
}

// refuseProtectedSigningFiles stops a signing change before anything is
// written when a rule covers a file the change would rewrite, add or remove:
// the root, which carries the Signing field, signing.go, or the trust keys
// enabling writes. A change that leaves those files as they are goes ahead.
// Every route that changes the signing block calls it: enable and disable
// signing, and commitSetting for gtb set, gtb unset and the wizard.
func (g *Generator) refuseProtectedSigningFiles(before, after Manifest) error {
	signingGoExists, _ := afero.Exists(g.props.FS, filepath.Join(g.config.Path, signingGoPath))

	for _, rel := range signingFilesChanging(before, after, signingGoExists) {
		if g.ignoreRules().State(rel) == StateManaged {
			continue
		}

		return errors.WithHintf(errors.Newf("%w: %s", ErrSigningFileProtected, rel),
			"Nothing was changed. Remove the rule with `gtb ignore remove %s` and run the command again.", rel)
	}

	return nil
}

// signingFilesChanging lists the files a change from before to after rewrites,
// adds or removes. Every route removes a signing.go an older gtb generated, so
// one that exists always changes.
func signingFilesChanging(before, after Manifest, signingGoExists bool) []string {
	var paths []string

	if rootSigningPosture(before) != rootSigningPosture(after) {
		paths = append(paths, signingRootPath)
	}

	if signingGoExists {
		paths = append(paths, signingGoPath)
	}

	if after.Properties.Signing.Enabled && !before.Properties.Signing.Enabled {
		paths = append(paths, signingTrustKeysPath)
	}

	return paths
}

// rootSigning is the part of the signing block the root's Tool literal renders.
type rootSigning struct {
	keys, checksum                      bool
	requireSignature, requireCrosscheck bool
	keySource, externalKeyEmail         string
}

func rootSigningPosture(m Manifest) rootSigning {
	sg := m.Properties.Signing
	posture := rootSigning{
		keys:     sg.Enabled && manifestModulePath(m) != "",
		checksum: sg.RequireChecksum,
	}

	if sg.Enabled {
		posture.requireSignature = sg.RequireSignature
		posture.requireCrosscheck = sg.RequireExternalCrosscheck
		posture.keySource = normalisedKeySource(sg.KeySource)
		posture.externalKeyEmail = sg.ExternalKeyEmail
	}

	return posture
}

// postureOf is what a root's Signing literal renders, read back by value.
func (l rootSigningLiteral) postureOf() rootSigning {
	isTrue := func(b *bool) bool { return b != nil && *b }

	return rootSigning{
		keys:              l.embedsKeys,
		checksum:          isTrue(l.requireChecksum),
		requireSignature:  isTrue(l.requireSignature),
		requireCrosscheck: isTrue(l.requireExternalCrosscheck),
		keySource:         normalisedKeySource(stringOrEmpty(l.keySource)),
		externalKeyEmail:  stringOrEmpty(l.externalKeyEmail),
	}
}

// applySigningCI re-renders the file that runs GoReleaser, so the release job
// gains or loses its signer and OIDC identity along with the signs block. A file
// that is ignored, edited or supplied by a template source is left as it is with
// an advisory, and a deleted file stays deleted. With no key id the release
// pipeline is not signing, so nothing changes.
func (g *Generator) applySigningCI(m *Manifest) {
	if m.Properties.Signing.KeyID == "" {
		return
	}

	data := g.buildSkeletonTemplateData(*m)

	ci := ciSkeletonFor(data.ForgeBackend, data.ReleaseProvider)
	if ci.releaseFile == "" {
		return
	}

	fullPath := filepath.Join(g.config.Path, ci.releaseFile)
	if exists, _ := afero.Exists(g.props.FS, fullPath); !exists {
		return
	}

	switch {
	case g.ignoreRules().IsIgnored(ci.releaseFile):
		g.adviseSigningCI(ci.releaseFile, "it is listed in .gtb/ignore")
	case templateSourceSupplies(m, ci.releaseFile):
		g.adviseSigningCI(ci.releaseFile, "a template source supplies it")
	default:
		err := g.renderEmbeddedAsset(m, ci.fsys, ci.root+"/"+ci.releaseFile, ci.releaseFile, data)

		switch {
		case err != nil:
			g.adviseSigningCI(ci.releaseFile, err.Error())
		case g.conflicts.wasKept(ci.releaseFile):
			g.adviseSigningCI(ci.releaseFile, "it has edits gtb won't overwrite")
		}
	}

	if m.Properties.Signing.SignsWithKMS() {
		g.props.Logger.Info("Set the SIGNER_ROLE_ARN CI variable to the KMS signer role, or the release job can't sign.",
			"path", ci.releaseFile)
	}
}

func templateSourceSupplies(m *Manifest, relPath string) bool {
	for _, source := range m.Properties.Templates {
		if _, ok := source.Hashes[relPath]; ok {
			return true
		}
	}

	return false
}

func (g *Generator) adviseSigningCI(relPath, reason string) {
	g.props.Logger.Warn(
		"CI file not modified: bring its release job into line with release signing by hand (sigillum on PATH, OIDC credentials on a tag, --skip=sign otherwise).",
		"path", relPath, "reason", reason)
}

// regenerateGoreleaserAsset renders the whole .goreleaser.yaml skeleton asset
// from the manifest. It is the absent-file fallback for applyGoreleaserSigns:
// with no file on disk there is no customisation to lose, so a full render is
// safe and produces a complete release config with (or without) the signs
// block for the current posture. It is NOT used when the file already exists,
// which goes through the ignore-aware, structure-preserving injection in
// applyGoreleaserSigns so a customised file is never clobbered (issue #4).
func (g *Generator) regenerateGoreleaserAsset(m *Manifest) {
	err := g.renderEmbeddedAsset(m, skeletonAssets, goreleaserAssetEmbedPath, goreleaserAssetRelPath, g.buildSkeletonTemplateData(*m))
	if err != nil {
		g.props.Logger.Warn("skipped", "path", goreleaserAssetRelPath, "error", err)
	}
}

// renderEmbeddedAsset renders one embedded skeleton file through the usual
// conflict check and records its hash on the manifest for the caller to persist.
func (g *Generator) renderEmbeddedAsset(m *Manifest, fsys fs.FS, embedPath, relPath string, data skeletonTemplateData) error {
	content, err := fs.ReadFile(fsys, embedPath)
	if err != nil {
		return errors.Newf("failed to read embedded %s: %w", embedPath, err)
	}

	if m.Hashes == nil {
		m.Hashes = make(map[string]string)
	}

	hash, err := g.renderAndHashSkeletonTemplate(filepath.Join(g.config.Path, relPath), relPath, string(content), data, m.Hashes)
	if err != nil {
		return err
	}

	recordSkeletonHash(m.Hashes, relPath, hash)

	return nil
}

// writeManifest serialises a manifest back to .gtb/manifest.yaml,
// preserving the project's two-space indentation.
func (g *Generator) writeManifest(m *Manifest) error {
	return g.marshalManifestFile(ManifestPathFor(g.config.Path), m)
}

func (g *Generator) writeSigningKeyDirs(root string) error {
	for _, dir := range signingKeyDirs {
		if err := g.writeGitkeep(filepath.Join(root, dir)); err != nil {
			return err
		}
	}

	return nil
}

// warnKeptSigningPosture says when a .gtb/ignore rule keeps signing.go or the
// root without the signing posture the manifest asks for. Keeping the file is
// what the rule asked for, so the run warns rather than refuses (W-558).
func (g *Generator) warnKeptSigningPosture(m Manifest) {
	if g.ignoreRules().State(signingGoPath) != StateManaged && !g.keptSigningGoMatches() {
		g.warnSigningPostureNotShipped(signingGoPath)
	}

	if g.ignoreRules().State(signingRootPath) != StateManaged && !g.keptRootCarriesSigning(m) {
		g.warnSigningPostureNotShipped(signingRootPath)
	}
}

func (g *Generator) warnSigningPostureNotShipped(rel string) {
	g.props.Logger.Warn("a .gtb/ignore rule keeps this file without the manifest's signing settings, so the built tool does not have them",
		"path", rel, "remedy", "gtb ignore remove "+rel)
}

// keptSigningGoMatches reports that no signing.go is left, since no posture
// is written there any more.
func (g *Generator) keptSigningGoMatches() bool {
	exists, _ := afero.Exists(g.props.FS, filepath.Join(g.config.Path, signingGoPath))

	return !exists
}

// keptRootCarriesSigning compares the posture the root's Signing literal
// renders, by value, with the manifest's.
func (g *Generator) keptRootCarriesSigning(m Manifest) bool {
	content, _ := afero.ReadFile(g.props.FS, filepath.Join(g.config.Path, signingRootPath))

	return rootSigningPosture(m) == readRootSigningLiteral(content).postureOf()
}

// refuseAKeptRootThatWeakensSigning stops any sync before it writes when a
// .gtb/ignore rule keeps the root and the root would ship a weaker signing
// posture than the manifest asks for. A kept file otherwise only warns
// (W-558); here that would be a release that stops verifying signatures
// (spec 0225 D4). Signing off is never refused.
func (g *Generator) refuseAKeptRootThatWeakensSigning(m Manifest) error {
	if !m.Properties.Signing.Enabled || g.ignoreRules().State(signingRootPath) == StateManaged {
		return nil
	}

	content, _ := afero.ReadFile(g.props.FS, filepath.Join(g.config.Path, signingRootPath))

	weaker := readRootSigningLiteral(content).weakerThan(m.Properties.Signing)
	if len(weaker) == 0 {
		return nil
	}

	return errors.WithHintf(errors.Newf("%w: %s needs %s", ErrSigningPostureNotKept, signingRootPath, strings.Join(weaker, ", ")),
		"Nothing was changed. Set each to the value shown in the Signing: literal in %s by hand, or remove the rule with `gtb ignore remove %s`, and run the command again.",
		signingRootPath, signingRootPath)
}
