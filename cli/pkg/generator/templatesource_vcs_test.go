package generator

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// gitState is every file under dir's .git, by path and content.
func gitState(t *testing.T, dir string) map[string]string {
	t.Helper()

	state := map[string]string{}
	tree := os.DirFS(filepath.Join(dir, ".git"))

	require.NoError(t, fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		content, err := fs.ReadFile(tree, p)
		state[p] = string(content)

		return err
	}))

	return state
}

func projectInGit(t *testing.T) (string, *props.Props) {
	t.Helper()

	project := filepath.Join(t.TempDir(), "project")
	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

	seedProject(t, p.FS, project, "mytool")
	initTemplateRepo(t, project)

	repo, err := git.PlainOpen(project)
	require.NoError(t, err)
	_, err = repo.CreateRemote(&gitconfig.RemoteConfig{Name: "origin", URLs: []string{"https://git.acme.test/mytool.git"}})
	require.NoError(t, err)

	return project, p
}

// quietGenerator skips the tidy and lint that follow a write.
func quietGenerator(p *props.Props, project string) *Generator {
	g := New(p, &Config{Path: project, Overwrite: "allow"})
	g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) { return nil, nil }

	return g
}

func assertManifestTracksNoGit(t *testing.T, p *props.Props, project string) {
	t.Helper()

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(project))
	require.NoError(t, err)

	for path := range m.Hashes {
		assert.False(t, isVCSPath(path), "project hashes track %s", path)
	}

	for _, source := range m.Properties.Templates {
		for path := range source.Hashes {
			assert.False(t, isVCSPath(path), "source hashes track %s", path)
		}
	}
}

func TestAddTemplateSource_LocalCheckoutLeavesTheProjectsGitAlone(t *testing.T) {
	t.Parallel()

	project, p := projectInGit(t)
	source := filepath.Join(t.TempDir(), "source")
	initTemplateRepo(t, source)

	before := gitState(t, project)

	g := quietGenerator(p, project)
	require.NoError(t, g.AddTemplateSource(context.Background(), TemplateSource{Type: TemplateSourceLocal, Name: "set", Location: source}))

	assert.Equal(t, before, gitState(t, project))
	assert.FileExists(t, filepath.Join(project, "SECURITY.md"), "the source's own files are still rendered")
	assertManifestTracksNoGit(t, p, project)
}

func TestAddTemplateSource_RealCloneLeavesTheProjectsGitAlone(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	project, p := projectInGit(t)
	source := filepath.Join(t.TempDir(), "source")
	sha := initTemplateRepo(t, source)

	before := gitState(t, project)

	g := quietGenerator(p, project)
	g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
		req.URL = source // the URL builder only makes https and ssh addresses

		return g.realCloneTemplate(req)
	})
	require.NoError(t, g.AddTemplateSource(context.Background(), TemplateSource{Type: TemplateSourceGit, Name: "set", Location: "acme/templates"}))

	assert.Equal(t, before, gitState(t, project))
	assert.FileExists(t, filepath.Join(project, "SECURITY.md"))
	assertManifestTracksNoGit(t, p, project)

	cached := cacheDirFor(filepath.Join(cache, "gtb", "templates"), "github.com", "acme", "templates", sha)
	assert.FileExists(t, filepath.Join(cached, "SECURITY.md"))
	assert.NoDirExists(t, filepath.Join(cached, ".git"))
}

// A manifest written before .git was skipped lists its files as the overlay's.
func TestRegenerateProject_ForgetsTrackedGitFiles(t *testing.T) {
	t.Parallel()

	project, p := projectInGit(t)
	source := filepath.Join(t.TempDir(), "source")
	initTemplateRepo(t, source)

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(project))
	require.NoError(t, err)

	stale := map[string]string{".git/config": "aa", ".git/HEAD": "bb"}
	m.Hashes = map[string]string{".git/config": "aa", ".git/HEAD": "bb"}
	m.Properties.Templates = []TemplateSource{{Type: TemplateSourceLocal, Name: "set", Location: source, Hashes: stale}}
	require.NoError(t, EncodeManifestFile(p.FS, ManifestPathFor(project), m))

	before := gitState(t, project)

	require.NoError(t, quietGenerator(p, project).RegenerateProject(context.Background()))

	assert.Equal(t, before, gitState(t, project))
	assertManifestTracksNoGit(t, p, project)
}

func TestFingerprintTree_IgnoresVersionControl(t *testing.T) {
	t.Parallel()

	memFS := afero.NewMemMapFs()
	writeLocalSource(t, memFS, "/set", map[string]string{"SECURITY.md": "x"})

	want, err := fingerprintTree(memFS, "/set")
	require.NoError(t, err)

	writeLocalSource(t, memFS, "/set", map[string]string{".git/HEAD": "ref", "sub/.hg/store": "y"})

	got, err := fingerprintTree(memFS, "/set")
	require.NoError(t, err)
	assert.Equal(t, want, got, "a commit in the source is not drift")
}

func TestIsProtectedOverlayPath_VersionControl(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		".git": true, ".git/config": true, ".GIT/config": true, "sub/.git/hooks/post-commit": true,
		".hg/hgrc": true, ".svn/entries": true, ".jj/repo": true, ".bzr/branch": true,
		".gitignore": false, ".gitlab-ci.yml": false, ".github/workflows/ci.yaml": false, "docs/git.md": false,
	} {
		assert.Equal(t, want, isProtectedOverlayPath(path), path)
	}
}

func TestGitSource_RefusesACommitThatIsNotThePin(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	project, p := projectInGit(t)
	pin, other := strings.Repeat("a", 40), strings.Repeat("b", 40)

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(project))
	require.NoError(t, err)

	m.Properties.Templates = []TemplateSource{{Type: TemplateSourceGit, Location: "acme/templates", Resolved: pin}}
	require.NoError(t, EncodeManifestFile(p.FS, ManifestPathFor(project), m))

	g := quietGenerator(p, project)
	g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
		assert.Equal(t, pin, req.Commit)

		return cloneResult{ResolvedSHA: other}, os.WriteFile(filepath.Join(req.TargetDir, "SECURITY.md"), []byte("other"), 0o600)
	})

	require.ErrorContains(t, g.RegenerateProject(t.Context()), "does not match pinned "+pin)
	assert.NoDirExists(t, cacheDirFor(filepath.Join(cache, "gtb", "templates"), "github.com", "acme", "templates", other))
	assert.NotEqual(t, "other", readGenerated(t, p.FS, filepath.Join(project, "SECURITY.md")))
}
