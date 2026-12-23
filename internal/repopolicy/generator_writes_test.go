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
// are writers of something else, or have not moved onto it yet (spec 0234 D11).
var generatorWriters = map[string]int{
	// These stay.
	"cli/pkg/generator/project_files.go":        7,  // the gate
	"cli/pkg/generator/materialise.go":          12, // the staged commit and its rollback
	"cli/pkg/generator/manifest.go":             1,  // the manifest
	"cli/pkg/generator/manifest_scan.go":        1,  // the .gtb folder
	"cli/pkg/generator/provenance.go":           3,  // part of the manifest
	"cli/pkg/generator/ignore.go":               4,  // .gtb/ignore
	"cli/pkg/generator/templatesource_fetch.go": 9,  // the template cache
	"cli/pkg/generator/stubs.go":                1,  // a read, through go/build's OpenFile hook
	"cli/pkg/generator/dryrun.go":               5,  // a temporary copy of the project
	"cli/pkg/generator/tty_unix.go":             1,  // opens the terminal
	"cli/pkg/generator/tty_windows.go":          1,  // opens the terminal

	// These move onto the gate, one group per merge request (spec 0234).
	"cli/pkg/agent/tools.go":                      1,
	"cli/pkg/generator/adapters.go":               4,
	"cli/pkg/generator/docs.go":                   12,
	"cli/pkg/generator/docs_migrate.go":           3,
	"cli/pkg/generator/external.go":               2,
	"cli/pkg/generator/feature_specs.go":          1,
	"cli/pkg/generator/gitlab_rotation_wiring.go": 1,
	"cli/pkg/generator/gomod_seed.go":             2,
	"cli/pkg/generator/plugin_keys.go":            2,
	"cli/pkg/generator/plugin_revocation.go":      6,
	"cli/pkg/generator/removal.go":                2,
	"cli/pkg/generator/retired.go":                1,
	"cli/pkg/generator/rotation_wiring.go":        1,
	"cli/pkg/generator/settings_skeleton.go":      2,
	"cli/pkg/generator/signing.go":                2,
	"cli/pkg/generator/signing_goreleaser.go":     3,
	"cli/pkg/generator/skeleton.go":               9,
	"cli/pkg/generator/templatesource_apply.go":   1,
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
