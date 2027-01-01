package generator

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func projectFilesOf(t *testing.T, fs afero.Fs) map[string]string {
	t.Helper()

	files := map[string]string{}

	require.NoError(t, afero.Walk(fs, "/work", func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}

		content, err := afero.ReadFile(fs, path)
		files[strings.TrimPrefix(path, "/work/")] = string(content)

		return err
	}))

	return files
}

func copyOfProject(t *testing.T, files map[string]string) afero.Fs {
	t.Helper()

	fs := afero.NewMemMapFs()
	for path, content := range files {
		require.NoError(t, afero.WriteFile(fs, "/work/"+path, []byte(content), DefaultFileMode))
	}

	return fs
}

// The preview names the files the run then changes, no more and no fewer (#386).
func TestGenerateDryRun_NamesWhatTheRunChanges(t *testing.T) {
	t.Parallel()

	scaffold := afero.NewMemMapFs()
	cfg := bootstrapSkeletonConfig("/work", ManifestBootstrap{})
	cfg.Features = nil
	require.NoError(t, newSkeletonGeneratorForTest(t, scaffold).GenerateSkeleton(context.Background(), cfg))

	generate := func(fs afero.Fs, cfg Config) (*Generator, error) {
		g := newSkeletonGeneratorForTest(t, fs)
		cfg.Path, cfg.NonInteractive = "/work", true
		*g.config = cfg

		return g, g.Generate(context.Background())
	}

	_, err := generate(scaffold, Config{Name: "deploy", Short: "Deploy", Parent: "root"})
	require.NoError(t, err)

	before := projectFilesOf(t, scaffold)
	protected := true

	for name, cfg := range map[string]Config{
		"a top-level command": {Name: "greet", Short: "Greet", Parent: "root"},
		"a first subcommand":  {Name: "web", Short: "Web", Parent: "deploy"},
		"assets":              {Name: "greet", Short: "Greet", Parent: "root", WithAssets: true},
		"a protected command": {Name: "greet", Short: "Greet", Parent: "root", Protected: &protected},
		"a command again":     {Name: "deploy", Short: "Ship it", Parent: "root", Force: true},
		"a page with no model to write it": {
			Name: "deploy", Short: "Ship it", Parent: "root", Force: true, UpdateDocs: true, AIProvider: "no-such-provider",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			real, preview := copyOfProject(t, before), copyOfProject(t, before)

			_, err := generate(real, cfg)
			require.NoError(t, err)

			after := projectFilesOf(t, real)

			var created, modified, deleted []string

			for path, content := range after {
				switch old, existed := before[path]; {
				case !existed:
					created = append(created, path)
				case old != content:
					modified = append(modified, path)
				}
			}

			for path := range before {
				if _, kept := after[path]; !kept {
					deleted = append(deleted, path)
				}
			}

			g := newSkeletonGeneratorForTest(t, preview)
			cfg.Path, cfg.NonInteractive, cfg.DryRun = "/work", true, true
			*g.config = cfg

			result, err := g.GenerateDryRun(context.Background())
			require.NoError(t, err)

			assert.ElementsMatch(t, created, pathsOf(result.Created), "created")
			assert.ElementsMatch(t, modified, pathsOf(result.Modified), "modified")
			assert.ElementsMatch(t, deleted, result.Deleted, "deleted")
			assert.Equal(t, before, projectFilesOf(t, preview), "a preview writes nothing")

			for _, file := range result.Created {
				assert.Equal(t, after[file.Path], string(file.Content), file.Path)
			}
		})
	}
}

// The mock fails the test on any call it wasn't told to expect.
func TestGenerateDryRun_LeavesOutAPageAModelWouldRewrite(t *testing.T) {
	t.Parallel()

	g := newSkeletonGeneratorForTest(t, projectWithDeploy(t))
	g.chatClient = new(MockChatClient)
	*g.config = Config{
		Path: "/work", NonInteractive: true, Name: "deploy", Short: "Ship it", Parent: "root", Force: true, UpdateDocs: true,
	}

	result, err := g.GenerateDryRun(context.Background())
	require.NoError(t, err)

	changed := pathsOf(result.Modified)
	assert.Contains(t, changed, "pkg/cmd/deploy/cmd.go")

	for _, path := range changed {
		assert.False(t, strings.HasPrefix(path, "docs/") && strings.Contains(path, "deploy"), path)
	}
}

// An unknown provider makes the model step fail, and a failure is written into
// the command's file.
func TestGenerateDryRun_AsksNoModelToWriteTheCommand(t *testing.T) {
	t.Parallel()

	script := filepath.Join(t.TempDir(), "backup.sh")
	require.NoError(t, os.WriteFile(script, []byte("echo hi\n"), 0o600))

	for name, cfg := range map[string]Config{
		"a prompt": {Prompt: "back it up"},
		"a script": {ScriptPath: script},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g := newSkeletonGeneratorForTest(t, projectWithDeploy(t))
			cfg.Path, cfg.NonInteractive, cfg.Name, cfg.Short, cfg.Parent = "/work", true, "backup", "Back up", "root"
			cfg.AIProvider = "no-such-provider"
			*g.config = cfg

			result, err := g.GenerateDryRun(context.Background())
			require.NoError(t, err)
			require.Contains(t, pathsOf(result.Created), "pkg/cmd/backup/main.go")

			for _, file := range result.Created {
				assert.NotContains(t, string(file.Content), "AI generation failed", file.Path)
			}
		})
	}
}

func TestRegenerateProjectDryRun_ListsTheDocsPages(t *testing.T) {
	t.Parallel()

	const page = "docs/reference/cli/deploy.md"

	fs := projectWithDeploy(t)
	require.NoError(t, fs.Remove("/work/"+page))

	g := newSkeletonGeneratorForTest(t, fs)
	*g.config = Config{Path: "/work", NonInteractive: true, DryRun: true}

	result, err := g.RegenerateProjectDryRun(context.Background())
	require.NoError(t, err)
	assert.Contains(t, pathsOf(result.Created), page)

	g = newSkeletonGeneratorForTest(t, fs)
	*g.config = Config{Path: "/work", NonInteractive: true}
	require.NoError(t, g.RegenerateProject(context.Background()))

	written, err := afero.Exists(fs, "/work/"+page)
	require.NoError(t, err)
	assert.True(t, written, "the real run writes the page the preview named")
}

// No model is set up here, so the run writes the page again itself.
func TestRegenerateProjectDryRun_ListsAPageUpdateDocsRewrites(t *testing.T) {
	t.Parallel()

	const page = "docs/reference/cli/deploy.md"

	fs := projectWithDeploy(t)
	require.NoError(t, afero.WriteFile(fs, "/work/"+page, []byte("# My own page\n"), DefaultFileMode))

	cfg := Config{Path: "/work", NonInteractive: true, UpdateDocs: true, AIProvider: "no-such-provider"}

	g := newSkeletonGeneratorForTest(t, fs)
	*g.config = cfg
	g.config.DryRun = true

	result, err := g.RegenerateProjectDryRun(context.Background())
	require.NoError(t, err)
	assert.Contains(t, pathsOf(result.Modified), page)

	g = newSkeletonGeneratorForTest(t, fs)
	*g.config = cfg
	require.NoError(t, g.RegenerateProject(context.Background()))

	after, err := afero.ReadFile(fs, "/work/"+page)
	require.NoError(t, err)
	assert.NotEqual(t, "# My own page\n", string(after), "the real run rewrites the page the preview named")
}

func projectWithDeploy(t *testing.T) afero.Fs {
	t.Helper()

	fs := afero.NewMemMapFs()
	cfg := bootstrapSkeletonConfig("/work", ManifestBootstrap{})
	cfg.Features = nil
	require.NoError(t, newSkeletonGeneratorForTest(t, fs).GenerateSkeleton(context.Background(), cfg))

	g := newSkeletonGeneratorForTest(t, fs)
	*g.config = Config{Path: "/work", NonInteractive: true, Name: "deploy", Short: "Deploy", Parent: "root"}
	require.NoError(t, g.Generate(context.Background()))

	return fs
}

func pathsOf(files []FilePreview) []string {
	paths := map[string]bool{}
	for _, f := range files {
		paths[f.Path] = true
	}

	return slices.Collect(maps.Keys(paths))
}
