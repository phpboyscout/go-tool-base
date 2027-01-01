package repopolicy

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// generatorWriters counts the direct writes and deletes each generator file may
// make. projectFiles is the one that decides for a project's files; the others
// are writers of something else (spec 0234 D11).
var generatorWriters = map[string]int{
	"cli/pkg/generator/project_files.go":        13, // the gate
	"cli/pkg/generator/materialise.go":          13, // the staged copy, its commit and its rollback
	"cli/pkg/generator/manifest.go":             1,  // the manifest
	"cli/pkg/generator/manifest_scan.go":        1,  // the .gtb folder
	"cli/pkg/generator/skeleton.go":             1,  // the .gtb folder of a new project
	"cli/pkg/generator/provenance.go":           3,  // part of the manifest
	"cli/pkg/generator/ignore.go":               2,  // .gtb/ignore
	"cli/pkg/generator/templatesource_fetch.go": 9,  // the template cache
	"cli/pkg/generator/read_only_fs.go":         1,  // opens to read, and refuses to write
	"cli/pkg/generator/stubs.go":                1,  // a read, through go/build's OpenFile hook
	"cli/pkg/generator/dryrun.go":               5,  // a temporary copy of the project
	"cli/pkg/generator/tty_unix.go":             1,  // opens the terminal
	"cli/pkg/generator/tty_windows.go":          1,  // opens the terminal
}

// writableHolders are the files that may ask for the filesystem under the
// generator's read-only one, and what each does with it (spec 0234 D11).
var writableHolders = map[string]string{
	"cli/pkg/generator/read_only_fs.go":         "defines it, and asks whether it is the disk",
	"cli/pkg/generator/project_files.go":        "the gate",
	"cli/pkg/generator/regenerate.go":           "stages the gate's writes, committed together",
	"cli/pkg/generator/sync.go":                 "stages the gate's writes, committed together",
	"cli/pkg/generator/manifest.go":             "the manifest",
	"cli/pkg/generator/manifest_scan.go":        "the .gtb folder",
	"cli/pkg/generator/skeleton.go":             "the .gtb folder of a new project, and its ignore file",
	"cli/pkg/generator/provenance.go":           "part of the manifest",
	"cli/pkg/generator/protection.go":           ".gtb/ignore",
	"cli/pkg/generator/removal.go":              ".gtb/ignore",
	"cli/pkg/generator/templatesource_fetch.go": "the template cache",
	"cli/pkg/generator/dryrun.go":               "the overlay's base, which the overlay only reads",
}

// writingCalls are the names that write, delete, rename or create a folder on
// an afero or os filesystem.
var writingCalls = map[string]bool{
	"WriteFile": true, "WriteReader": true, "SafeWriteReader": true,
	"Create": true, "CreateTemp": true, "TempFile": true, "TempDir": true, "MkdirTemp": true, "OpenFile": true,
	"Mkdir": true, "MkdirAll": true, "Remove": true, "RemoveAll": true, "Rename": true,
	"Link": true, "Symlink": true, "SymlinkIfPossible": true, "Truncate": true,
	"Chmod": true, "Chown": true, "Chtimes": true, "CopyFS": true,
}

// TestTheGeneratorWritesThroughOneGate fails when generator code writes to or
// deletes from a filesystem outside the listed files, or more often than listed.
// It reads the syntax tree, so an import alias, a line break or a method value
// does not hide a write.
func TestTheGeneratorWritesThroughOneGate(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	found := map[string]int{}

	for _, f := range listGoFiles(t, root) {
		if strings.HasSuffix(f, "_test.go") ||
			!strings.HasPrefix(f, "cli/pkg/generator/") && !strings.HasPrefix(f, "cli/pkg/agent/") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, f), nil, parser.SkipObjectResolution)
		require.NoError(t, err)

		if n := countWrites(file); n > 0 {
			found[f] = n
		}
	}

	assert.Equal(t, generatorWriters, found,
		"write or delete a project's files through projectFiles (cli/pkg/generator/project_files.go); "+
			"when you move a writer there, lower its count here")
}

// TestOnlyTheListedFilesHoldAWritableFilesystem fails when another generator
// file calls writable.
func TestOnlyTheListedFilesHoldAWritableFilesystem(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	found := map[string]bool{}

	for _, f := range listGoFiles(t, root) {
		if strings.HasSuffix(f, "_test.go") || !strings.HasPrefix(f, "cli/pkg/generator/") {
			continue
		}

		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(root, f), nil, parser.SkipObjectResolution)
		require.NoError(t, err)

		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "writable" {
				found[f] = true
			}

			return true
		})
	}

	for f := range found {
		assert.NotEmpty(t, writableHolders[f], "%s calls writable: change project files through projectFiles instead", f)
	}

	for f := range writableHolders {
		assert.True(t, found[f], "%s is in writableHolders and no longer calls writable", f)
	}
}

func countWrites(file *ast.File) int {
	writes := 0

	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && writingCalls[sel.Sel.Name] {
			writes++
		}

		return true
	})

	return writes
}

func TestCountWrites(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		body string
		want int
	}{
		"a read":          {"afero.ReadFile(fs, p)", 0},
		"an alias":        {"a.WriteFile(fs, p, nil, 0)", 1},
		"a line break":    {"fs.\nRemove(p)", 1},
		"a method value":  {"del := fs.RemoveAll\ndel(p)", 1},
		"a nested filing": {"g.props.FS.Rename(p, q)", 1},
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nfunc f() {\n"+tt.body+"\n}\n", 0)
		require.NoError(t, err, name)
		assert.Equal(t, tt.want, countWrites(file), name)
	}
}
