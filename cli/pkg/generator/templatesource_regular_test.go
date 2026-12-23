package generator

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkedSource is a committed template source in which name links to a file
// outside it.
func linkedSource(t *testing.T, name string) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege on Windows")
	}

	dir := t.TempDir()
	outside := filepath.Join(dir, "outside.yaml")
	require.NoError(t, os.WriteFile(outside, []byte("contract: 1\n"), 0o600))

	source := filepath.Join(dir, "source")
	initTemplateRepo(t, source)

	link := filepath.Join(source, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	target, err := filepath.Rel(filepath.Dir(link), outside)
	require.NoError(t, err)
	require.NoError(t, os.Symlink(target, link))

	repo, err := git.PlainOpen(source)
	require.NoError(t, err)
	wt, err := repo.Worktree()
	require.NoError(t, err)
	_, err = wt.Add(name)
	require.NoError(t, err)
	_, err = wt.Commit("add a link", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com"}})
	require.NoError(t, err)

	return source
}

func TestAddTemplateSource_RefusesALinkInALocalSource(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"docs/notes.md", templateDescriptorName, templateReadmeName} {
		for _, dryRun := range []bool{false, true} {
			project, p := projectInGit(t)
			source := linkedSource(t, name)

			g := quietGenerator(p, project)
			g.config.DryRun = dryRun
			err := g.AddTemplateSource(context.Background(), TemplateSource{Type: TemplateSourceLocal, Name: "set", Location: source})

			require.ErrorContains(t, err, name+`" is not a regular file`, "%s, dry run: %t", name, dryRun)
			assert.NoFileExists(t, filepath.Join(project, "docs", "notes.md"))

			kept, readErr := os.ReadFile(filepath.Join(project, "SECURITY.md"))
			require.NoError(t, readErr)
			assert.Equal(t, "secure {{ .Name }}", string(kept), "the project's own file is not replaced by the source's rendered one")
		}
	}
}

func TestAddTemplateSource_RefusesALinkInAGitSource(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	project, p := projectInGit(t)
	source := linkedSource(t, "docs/notes.md")

	g := quietGenerator(p, project)
	g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
		req.URL = source

		return g.realCloneTemplate(req)
	})
	err := g.AddTemplateSource(context.Background(), TemplateSource{Type: TemplateSourceGit, Name: "set", Location: "acme/templates"})

	require.ErrorContains(t, err, "is not a regular file")
	assert.NoFileExists(t, filepath.Join(project, "docs", "notes.md"))
}

func TestCopyTree_RefusesALink(t *testing.T) {
	t.Parallel()

	dst := filepath.Join(t.TempDir(), "copy")
	require.ErrorContains(t, copyTree(afero.NewOsFs(), filepath.Join(linkedSource(t, "docs/notes.md"), "docs"), dst), "is not a regular file")
	assert.NoFileExists(t, filepath.Join(dst, "notes.md"))
}
