package generator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// TestGitTemplateSource_RealCloneResolvesAndPins exercises the production
// provider-aware clone leg (realCloneTemplate → pkg/vcs/repo) against a real
// on-disk git repository — no network. It proves the clone resolves a ref to a
// concrete commit, checks it out, and returns the matching SHA. The clone URL
// builder and validation are deliberately bypassed here (they enforce
// https/ssh transports); this test targets the clone+resolve+checkout leg the
// generator wires into the SHA-keyed cache.
func TestGitTemplateSource_RealCloneResolvesAndPins(t *testing.T) {
	t.Parallel()

	testutil.SkipIfNotIntegration(t, "vcs")

	srcRepo := filepath.Join(t.TempDir(), "tmpl-repo")
	wantSHA := initTemplateRepo(t, srcRepo)

	target := filepath.Join(t.TempDir(), "clone")

	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop()}
	g := New(p, &Config{}).EnableRealTemplateClone()

	res, err := g.cloneTemplate(cloneRequest{URL: srcRepo, Ref: "master", TargetDir: target})
	require.NoError(t, err)
	assert.Equal(t, wantSHA, res.ResolvedSHA, "clone resolves the ref to its commit SHA")

	// The checked-out tree contains the template file.
	content, err := os.ReadFile(filepath.Join(target, "SECURITY.md"))
	require.NoError(t, err)
	assert.Equal(t, "secure {{ .Name }}", string(content))
}

// TestGitTemplateSource_OverlayAndOfflineRegenerate exercises the full git
// overlay + SHA-keyed cache + offline regenerate path with the clone leg faked
// (the real clone is covered above). It proves the pin makes regenerate
// reproduce byte-identically with no clone available.
func TestGitTemplateSource_OverlayAndOfflineRegenerate(t *testing.T) {
	testutil.SkipIfNotIntegration(t, "vcs")

	srcRepo := filepath.Join(t.TempDir(), "tmpl-repo")
	wantSHA := initTemplateRepo(t, srcRepo)

	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	projectDir := filepath.Join(t.TempDir(), "project")
	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}

	g := quietGenerator(p, projectDir)
	// Fake clone delegates to a real clone of the local repo, so the cache is
	// populated exactly as production would, without an https transport.
	g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
		real := New(p, &Config{}).EnableRealTemplateClone()

		return real.cloneTemplate(cloneRequest{URL: srcRepo, Ref: req.Ref, Commit: req.Commit, TargetDir: req.TargetDir})
	})

	err := g.GenerateSkeleton(context.Background(), SkeletonConfig{
		Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: projectDir,
		Templates: []TemplateSource{{Type: TemplateSourceGit, Location: "acme/templates", Ref: "master", Name: "house"}},
	})
	require.NoError(t, err)

	content, err := os.ReadFile(filepath.Join(projectDir, "SECURITY.md"))
	require.NoError(t, err)
	assert.Equal(t, "secure mytool", string(content))

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(projectDir))
	require.NoError(t, err)
	require.Len(t, m.Properties.Templates, 1)
	assert.Equal(t, wantSHA, m.Properties.Templates[0].Resolved)

	// Offline regenerate from the warm SHA cache (no clone wired).
	g2 := quietGenerator(p, projectDir)
	require.NoError(t, g2.RegenerateProject(context.Background()))

	again, err := os.ReadFile(filepath.Join(projectDir, "SECURITY.md"))
	require.NoError(t, err)
	assert.Equal(t, "secure mytool", string(again))
}

// A project cloned to a new machine has the pin and no cache, and the source may
// have moved on since.
func TestGitTemplateSource_ColdCacheFetchesThePin(t *testing.T) {
	testutil.SkipIfNotIntegration(t, "vcs")

	srcRepo := filepath.Join(t.TempDir(), "tmpl-repo")
	pin := initTemplateRepo(t, srcRepo)
	commitTemplate(t, srcRepo, "newer {{ .Name }}")

	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	projectDir := filepath.Join(t.TempDir(), "project")
	p := &props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}
	seedProject(t, p.FS, projectDir, "mytool")

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(projectDir))
	require.NoError(t, err)

	m.Properties.Templates = []TemplateSource{{Type: TemplateSourceGit, Location: "acme/templates", Ref: "master", Resolved: pin}}
	require.NoError(t, EncodeManifestFile(p.FS, ManifestPathFor(projectDir), m))

	g := quietGenerator(p, projectDir)
	g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
		req.URL = srcRepo

		return New(p, &Config{}).realCloneTemplate(req)
	})
	require.NoError(t, g.RegenerateProject(context.Background()))

	content, err := os.ReadFile(filepath.Join(projectDir, "SECURITY.md"))
	require.NoError(t, err)
	assert.Equal(t, "secure mytool", string(content))
}

func TestGitTemplateSource_RefIsABranchATagOrACommit(t *testing.T) {
	t.Parallel()

	testutil.SkipIfNotIntegration(t, "vcs")

	srcRepo := filepath.Join(t.TempDir(), "tmpl-repo")
	first := initTemplateRepo(t, srcRepo)

	src, err := git.PlainOpen(srcRepo)
	require.NoError(t, err)

	hash := plumbing.NewHash(first)
	_, err = src.CreateTag("light", hash, nil)
	require.NoError(t, err)
	annotated, err := src.CreateTag("annotated", hash, &git.CreateTagOptions{Message: "m", Tagger: &object.Signature{Name: "t", Email: "t@example.com"}})
	require.NoError(t, err)
	require.NoError(t, src.Storer.SetReference(plumbing.NewHashReference("refs/heads/feat/side", hash)))

	latest := commitTemplate(t, srcRepo, "newer {{ .Name }}")
	require.NoError(t, src.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(first), plumbing.NewHash(latest))))

	tagID := annotated.Hash().String()
	require.NoError(t, src.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(tagID), plumbing.NewHash(latest))))

	g := New(&props.Props{FS: afero.NewOsFs(), Logger: logger.NewNoop()}, &Config{})

	for ref, want := range map[string]string{
		"": latest, "master": latest, "feat/side": first, "light": first, "annotated": first, first: first, tagID: first,
	} {
		res, err := g.realCloneTemplate(cloneRequest{URL: srcRepo, Ref: ref, TargetDir: filepath.Join(t.TempDir(), "clone")})
		require.NoError(t, err, ref)
		assert.Equal(t, want, res.ResolvedSHA, ref)
	}

	res, err := g.realCloneTemplate(cloneRequest{URL: srcRepo, Ref: "master", Commit: first, TargetDir: filepath.Join(t.TempDir(), "clone")})
	require.NoError(t, err)
	assert.Equal(t, first, res.ResolvedSHA)

	missing := strings.Repeat("a", 40)
	require.NoError(t, src.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(missing), plumbing.NewHash(latest))))

	for _, req := range []cloneRequest{{Commit: missing}, {Ref: missing}} {
		req.URL, req.TargetDir = srcRepo, filepath.Join(t.TempDir(), "clone")
		_, err = g.realCloneTemplate(req)
		require.ErrorContains(t, err, "has no commit "+missing)
	}
}

// initTemplateRepo creates a git repo at dir with a single template file and
// returns the commit SHA.
func initTemplateRepo(t *testing.T, dir string) string {
	t.Helper()

	require.NoError(t, os.MkdirAll(dir, 0o755))

	_, err := git.PlainInit(dir, false)
	require.NoError(t, err)

	return commitTemplate(t, dir, "secure {{ .Name }}")
}

func commitTemplate(t *testing.T, dir, content string) string {
	t.Helper()

	repo, err := git.PlainOpen(dir)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(dir, "SECURITY.md"), []byte(content), 0o644))

	wt, err := repo.Worktree()
	require.NoError(t, err)
	_, err = wt.Add("SECURITY.md")
	require.NoError(t, err)

	hash, err := wt.Commit("init template", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@example.com"},
	})
	require.NoError(t, err)

	return hash.String()
}
