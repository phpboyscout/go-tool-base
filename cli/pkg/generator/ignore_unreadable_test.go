package generator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// unreadableIgnoreFs refuses to open the project's .gtb/ignore.
type unreadableIgnoreFs struct{ afero.Fs }

func (f unreadableIgnoreFs) Open(name string) (afero.File, error) {
	if filepath.ToSlash(name) == "/work/.gtb/ignore" {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
	}

	return f.Fs.Open(name)
}

func newUnreadableIgnoreProject(t *testing.T) (*Generator, afero.Fs) {
	t.Helper()

	g, fs, _ := newSealedNestedProject(t, "pkg/cmd/alpha/cmd.go sealed\n")
	g.props.FS = unreadableIgnoreFs{Fs: g.props.FS}
	g.config.Force = true
	g.config.Overwrite = OverwriteAllow

	return g, fs
}

// The file says which files gtb must leave alone, so not knowing what is in it
// is not the same as it being empty.
func TestUnreadableIgnoreFile_StopsEveryRunBeforeItWrites(t *testing.T) {
	t.Parallel()

	runs := map[string]func(*Generator) error{
		"regenerate project": func(g *Generator) error { return g.RegenerateProject(context.Background()) },
		"generate project": func(g *Generator) error {
			return g.GenerateSkeleton(context.Background(), SkeletonConfig{Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: "/work"})
		},
		"regenerate manifest": func(g *Generator) error { return g.RegenerateManifest(context.Background()) },
		"annotate a command": func(g *Generator) error {
			return g.SetMCPHints(context.Background(), "alpha", setup.MCPHints{Title: "Alpha"}, false)
		},
		"unprotect a command": func(g *Generator) error {
			_, err := g.SetProtection(context.Background(), "alpha", false)

			return err
		},
		"a single file": func(g *Generator) error {
			_, err := g.files().render("/work/pkg/cmd/alpha/cmd.go", frameworkFile, []byte("package alpha\n"))

			return err
		},
		"ignore check": func(g *Generator) error {
			_, err := g.CheckIgnorePaths([]string{"pkg/cmd/alpha/cmd.go"})

			return err
		},
	}

	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, fs := newUnreadableIgnoreProject(t)
			before := snapshotTree(t, fs)

			err := run(g)
			require.ErrorIs(t, err, os.ErrPermission)
			assert.Contains(t, err.Error(), ".gtb/ignore could not be read")
			assert.NotEmpty(t, errors.GetAllHints(err))
			assert.Equal(t, before, snapshotTree(t, fs), "nothing is written")
		})
	}
}

// An older project keeps the author's protected commands in the manifest.
func TestLoadIgnoreRules_AManifestItCannotReadIsAnError(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/ignore", []byte("justfile\n"), 0o644))

	_, err := LoadIgnoreRules(fs, "/work")
	require.NoError(t, err, "a project with no manifest yet has only the file's rules")

	require.NoError(t, afero.WriteFile(fs, "/work/.gtb/manifest.yaml", []byte("commands: [\n"), 0o644))

	_, err = LoadIgnoreRules(fs, "/work")
	require.Error(t, err)
}

// Each run checks before it asks, plans or fetches anything.
func TestUnreadableIgnoreFile_IsTheFirstThingReported(t *testing.T) {
	t.Parallel()

	t.Run("in a project", func(t *testing.T) {
		t.Parallel()

		g, _ := newUnreadableIgnoreProject(t)
		require.ErrorIs(t, g.verifyProject(), os.ErrPermission)
	})

	t.Run("in a new skeleton", func(t *testing.T) {
		t.Parallel()

		g, _ := newUnreadableIgnoreProject(t)
		err := g.generateSkeleton(context.Background(), SkeletonConfig{
			Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: "/work", PluginKeys: map[string][]byte{"key.asc": []byte("not a key")},
		})
		require.ErrorIs(t, err, os.ErrPermission, "not the plugin key, which is no key")
	})
}

func TestLoadIgnoreRules_ALinkToNothingIsAnError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".gtb"), 0o755))

	target := filepath.Join(t.TempDir(), "rules")
	require.NoError(t, os.WriteFile(target, []byte("justfile sealed\n"), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, ".gtb", "ignore")))

	fs := &readOnlyFS{Fs: afero.NewOsFs()}
	rules, err := LoadIgnoreRules(fs, dir)
	require.NoError(t, err)
	assert.True(t, rules.IsIgnored("justfile"))

	require.NoError(t, os.Remove(target))

	_, err = LoadIgnoreRules(fs, dir)
	require.ErrorContains(t, err, ".gtb/ignore could not be read")
	assert.NotEmpty(t, errors.GetAllHints(err))
}
