package generator

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const flatDocsManifest = "properties:\n  name: t\n  docs_layout: flat\ncommands:\n  - name: deploy\n"

func docsProject(t *testing.T, manifest string, files map[string]string) *Generator {
	t.Helper()

	g, root := newDocsPathGenerator(t, manifest)

	for rel, content := range files {
		require.NoError(t, afero.WriteFile(g.writable(), filepath.Join(root, rel), []byte(content), 0o644))
	}

	return g
}

func pageOf(t *testing.T, g *Generator, rel string) string {
	t.Helper()

	return readOrAbsent(t, g.writable(), filepath.Join(g.config.Path, rel))
}

// The migration moves everything or nothing (spec 0234 D4).
func TestMigrateFlatDocs_MovesNothingWhenOnePageCannotMove(t *testing.T) {
	t.Parallel()

	for name, extra := range map[string]map[string]string{
		"a plain rule on a page":      {".gtb/ignore": "docs/commands/deploy/index.md\n"},
		"a sealed rule on a page":     {".gtb/ignore": "docs/commands/deploy/index.md sealed\n"},
		"a rule on a new path":        {".gtb/ignore": "docs/reference/cli/deploy.md\n"},
		"a page already there":        {"docs/reference/cli/deploy.md": "MINE"},
		"two pages with one new path": {"docs/packages/index.md": "PKGS", "docs/packages/index/index.md": "A PACKAGE CALLED INDEX"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			files := map[string]string{
				"docs/commands/index.md":        "INDEX",
				"docs/commands/deploy/index.md": "DEPLOY",
			}
			for rel, content := range extra {
				files[rel] = content
			}

			g := docsProject(t, flatDocsManifest, files)

			require.NoError(t, g.migrateFlatDocsToDiataxis())

			for rel, content := range files {
				assert.Equal(t, content, pageOf(t, g, rel), rel)
			}

			assert.Contains(t, pageOf(t, g, ".gtb/manifest.yaml"), "docs_layout: flat")
			assert.NotEqual(t, "INDEX", pageOf(t, g, "docs/reference/cli/index.md"))
		})
	}
}

// The skeleton puts its own index pages in the new layout's folders even in a
// flat project. They give way to the project's pages unless someone wrote in one.
func TestMigrateFlatDocs_ReplacesOnlyAnUntouchedScaffoldedIndex(t *testing.T) {
	t.Parallel()

	const at = "docs/reference/cli/index.md"

	raw, err := skeletonAssets.ReadFile("assets/skeleton/" + at)
	require.NoError(t, err)

	scaffold := strings.ReplaceAll(string(raw), "{{ .Name }}", "t")
	require.NotContains(t, scaffold, "{{")

	older, _, found := strings.Cut(scaffold, "The command table below")
	require.True(t, found)

	for name, tc := range map[string]struct {
		page  string
		moved bool
	}{
		"as scaffolded":           {scaffold, true},
		"with a table":            {strings.Replace(scaffold, commandsIndex.block(""), commandsIndex.block("| a | b |\n"), 1), true},
		"from before the markers": {older, true},
		"with a line added":       {scaffold + "\nMy own words.\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g := docsProject(t, flatDocsManifest, map[string]string{"docs/commands/index.md": "INDEX", at: tc.page})

			require.NoError(t, g.migrateFlatDocsToDiataxis())

			want := tc.page
			if tc.moved {
				want = "INDEX"
			}

			assert.Equal(t, want, pageOf(t, g, at))
		})
	}
}

func TestMigrateFlatDocs_LeavesFilesItDoesNotRecognise(t *testing.T) {
	t.Parallel()

	g := docsProject(t, flatDocsManifest, map[string]string{
		"docs/commands/deploy/index.md":    "DEPLOY",
		"docs/commands/deploy/diagram.png": "PNG",
		"docs/commands/deploy/notes.md":    "NOTES",
	})

	// regenerate runs the migration on a staged filesystem.
	base := g.writable()
	staged := newStagedFS(base)
	g.props.FS = staged

	require.NoError(t, g.migrateFlatDocsToDiataxis())
	require.NoError(t, staged.materialise())

	g.props.FS = base

	assert.Equal(t, "DEPLOY", pageOf(t, g, "docs/reference/cli/deploy.md"), "notes.md must not replace the page")
	assert.Equal(t, "PNG", pageOf(t, g, "docs/commands/deploy/diagram.png"))
	assert.Equal(t, "NOTES", pageOf(t, g, "docs/commands/deploy/notes.md"))

	exists, err := afero.Exists(base, filepath.Join(g.config.Path, "docs/commands/deploy/index.md"))
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestPackagesIndex_KeepsWhatThePersonWrote(t *testing.T) {
	t.Parallel()

	const (
		index = "docs/explanation/components/index.md"
		page  = "docs/explanation/components/config.md"
		row   = "(config.md)"
	)

	marked := "# Components\n\nMy introduction.\n\n" + packagesIndex.block("| old |\n") + "\n\nMy ending.\n"

	for name, tc := range map[string]struct {
		before, ignore string
		has, hasNot    []string
		untouched      bool
	}{
		"prose around the markers": {before: marked, has: []string{"My introduction.", "My ending.", row}, hasNot: []string{"| old |"}},
		"an earlier skeleton's page": {
			before: "# Components\n\nMy introduction.\n\n" + packagesIndex.placeholder + "\n",
			has:    []string{"My introduction.", packagesIndex.start, row},
		},
		"an earlier gtb's table": {
			before: packagesIndex.header + "\n\n| Package | Description |\n| :--- | :--- |\n| old | x |\n",
			has:    []string{packagesIndex.start, row}, hasNot: []string{"| old |"},
		},
		"a page with no place for it": {before: "# Mine\n\nAll prose.\n", untouched: true},
		"a rule on the page":          {before: marked, ignore: index + "\n", untouched: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g := docsProject(t, diataxisPathManifest, map[string]string{
				index: tc.before, page: "# config\n", ".gtb/ignore": tc.ignore,
			})

			require.NoError(t, g.generatePackagesIndex())

			after := pageOf(t, g, index)

			if tc.untouched {
				assert.Equal(t, tc.before, after)
			}

			for _, want := range tc.has {
				assert.Contains(t, after, want)
			}

			for _, gone := range tc.hasNot {
				assert.NotContains(t, after, gone)
			}
		})
	}
}

func TestMkdocsNav_ARuleStopsTheEdit(t *testing.T) {
	t.Parallel()

	const nav = "site_name: t\nnav:\n  - Home: index.md\n"

	for name, tc := range map[string]struct {
		ignore  string
		changed bool
	}{
		"no rule":     {changed: true},
		"plain rule":  {ignore: "mkdocs.yml\n"},
		"sealed rule": {ignore: "mkdocs.yml sealed\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g := docsProject(t, diataxisPathManifest, map[string]string{"mkdocs.yml": nav, ".gtb/ignore": tc.ignore})

			require.NoError(t, g.regenerateMkdocsNav())
			assert.Equal(t, tc.changed, pageOf(t, g, "mkdocs.yml") != nav)
		})
	}
}
