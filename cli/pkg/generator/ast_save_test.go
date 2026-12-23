package generator

import (
	"errors"
	"os"
	"testing"

	"github.com/dave/dst"
	"github.com/dave/dst/decorator"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// A tree that does not print leaves the file it was read from as it was, and
// nothing beside it (#301).
func TestSaveAstFile_ARenderFailureLeavesTheFile(t *testing.T) {
	t.Parallel()

	// An import block, as a real cmd.go has: go/format reparses only then,
	// and the reparse is what refuses the tree.
	const original = "package start\n\nimport (\n\t\"fmt\"\n)\n\nfunc NewCmdStart() {\n\tfmt.Println()\n}\n"

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/p/start/cmd.go", []byte(original), DefaultFileMode))

	f, err := decorator.Parse(original)
	require.NoError(t, err)

	body := f.Decls[1].(*dst.FuncDecl).Body
	body.List = append(body.List, &dst.ExprStmt{X: &dst.CallExpr{
		Fun: &dst.SelectorExpr{X: dst.NewIdent("."), Sel: dst.NewIdent("NewCmdStop")},
	}})

	g := &Generator{config: &Config{Path: "/p"}, props: &props.Props{FS: fs, Logger: logger.NewNoop()}}

	require.Error(t, g.saveAstFile(f, "/p/start/cmd.go"))

	got, err := afero.ReadFile(fs, "/p/start/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, original, string(got))

	entries, err := afero.ReadDir(fs, "/p/start")
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left behind")
}

func TestSaveAstFile_WritesTheRenderedTree(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/p/start/cmd.go", []byte("package start\n"), DefaultFileMode))

	f, err := decorator.Parse("package start\n\nfunc NewCmdStart() {}\n")
	require.NoError(t, err)

	g := &Generator{config: &Config{Path: "/p"}, props: &props.Props{FS: fs, Logger: logger.NewNoop()}}
	require.NoError(t, g.saveAstFile(f, "/p/start/cmd.go"))

	got, err := afero.ReadFile(fs, "/p/start/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, "package start\n\nfunc NewCmdStart() {}\n", string(got))

	entries, err := afero.ReadDir(fs, "/p/start")
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}

// halfWriteFs fails every write after storing half of it, as a full disk does.
type halfWriteFs struct{ afero.Fs }

func (h halfWriteFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	f, err := h.Fs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}

	return halfWriteFile{f}, nil
}

type halfWriteFile struct{ afero.File }

func (h halfWriteFile) Write(p []byte) (int, error) {
	n, _ := h.File.Write(p[:len(p)/2])

	return n, errNoSpace
}

// renameFailFs refuses every rename.
type renameFailFs struct{ afero.Fs }

func (renameFailFs) Rename(string, string) error { return errNoSpace }

var errNoSpace = errors.New("no space left on device")

func TestSaveAstFile_AFailedWriteLeavesTheFile(t *testing.T) {
	t.Parallel()

	for name, wrap := range map[string]func(afero.Fs) afero.Fs{
		"partway through the write": func(fs afero.Fs) afero.Fs { return halfWriteFs{fs} },
		"at the replace":            func(fs afero.Fs) afero.Fs { return renameFailFs{fs} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			const original = "package start\n"

			base := afero.NewMemMapFs()
			require.NoError(t, afero.WriteFile(base, "/p/start/cmd.go", []byte(original), DefaultFileMode))

			f, err := decorator.Parse("package start\n\nfunc NewCmdStart() {}\n")
			require.NoError(t, err)

			g := &Generator{config: &Config{Path: "/p"}, props: &props.Props{FS: wrap(base), Logger: logger.NewNoop()}}
			require.ErrorIs(t, g.saveAstFile(f, "/p/start/cmd.go"), errNoSpace)

			got, err := afero.ReadFile(base, "/p/start/cmd.go")
			require.NoError(t, err)
			assert.Equal(t, original, string(got))

			entries, err := afero.ReadDir(base, "/p/start")
			require.NoError(t, err)
			assert.Len(t, entries, 1, "no temporary file is left behind")
		})
	}
}

func TestSaveAstFile_KeepsTheFilesMode(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/p/start/cmd.go", []byte("package start\n"), 0o600))

	f, err := decorator.Parse("package start\n\nfunc NewCmdStart() {}\n")
	require.NoError(t, err)

	g := &Generator{config: &Config{Path: "/p"}, props: &props.Props{FS: fs, Logger: logger.NewNoop()}}
	require.NoError(t, g.saveAstFile(f, "/p/start/cmd.go"))

	info, err := fs.Stat("/p/start/cmd.go")
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}
