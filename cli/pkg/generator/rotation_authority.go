package generator

import (
	"bytes"
	"path/filepath"

	"github.com/spf13/afero"
)

const (
	rotationAuthorityField  = "RotationAuthorityKeys"
	rotationAuthoritySource = "RotationAuthorityKeys: trustkeys.RotationAuthorityKeys(),"
	signingConfigType       = "SigningConfig"
)

// rotationAuthorityWired reports whether the project at root keeps its
// release-rotation key. gtb does not set one up: it keeps the one the project
// already uses, for as long as there is a key, or a rule keeps the root file.
func (g *Generator) rotationAuthorityWired(root string) bool {
	if g.holdsRotationKey(root) {
		return g.usesRotationAuthority(root)
	}

	return g.rootNamesRotationAuthority(root) && g.ignoreRules().State(signingRootPath) != StateManaged
}

// usesRotationAuthority reads the root file, or trustkeys.go while the root
// sets up no signing: gtb disable signing leaves that file as it was.
func (g *Generator) usesRotationAuthority(root string) bool {
	if g.projectFileNames(root, signingRootPath, signingConfigType) {
		return g.rootNamesRotationAuthority(root)
	}

	return g.rootNamesRotationAuthority(root) || g.projectFileNames(root, signingTrustKeysPath, rotationAuthorityField)
}

func (g *Generator) rootNamesRotationAuthority(root string) bool {
	return g.projectFileNames(root, signingRootPath, rotationAuthorityField)
}

func (g *Generator) projectFileNames(root, rel, name string) bool {
	content, err := afero.ReadFile(g.props.FS, filepath.Join(root, rel))

	return err == nil && bytes.Contains(content, []byte(name))
}

func (g *Generator) holdsRotationKey(root string) bool {
	keys, err := afero.Glob(g.props.FS, filepath.Join(root, signingRotationDir, "*.pub"))

	return err == nil && len(keys) > 0
}

// warnRotationAuthority says what happens to a release-rotation key the
// project holds. Call it before the root is rendered.
func (g *Generator) warnRotationAuthority() {
	if !g.holdsRotationKey(g.config.Path) {
		return
	}

	if g.usesRotationAuthority(g.config.Path) {
		g.props.Logger.Warn(signingRotationDir + "/ holds a release-rotation key. gtb no longer sets this up for new projects. Yours keeps working.")

		return
	}

	g.props.Logger.Warn(signingRotationDir+"/ holds a release-rotation key that the tool does not use. "+
		"gtb no longer sets this up for new projects. If the tool used it before, add the line back to props.SigningConfig by hand, then run gtb regenerate project.",
		"path", signingRootPath, "line", rotationAuthoritySource)
}
