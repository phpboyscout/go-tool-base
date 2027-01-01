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

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// A change of sources that can't be regenerated leaves every file as it was,
// whichever source is the broken one (#376).
func TestTemplateManage_AFailedChangeLeavesTheProjectAlone(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	for name, change := range map[string]func(*Generator) error{
		"add": func(g *Generator) error {
			return g.AddTemplateSource(context.Background(), TemplateSource{Type: TemplateSourceLocal, Location: "/more", Name: "more"})
		},
		"remove": func(g *Generator) error { return g.RemoveTemplateSource(context.Background(), "house") },
		"update": func(g *Generator) error { return g.UpdateTemplateSource(context.Background(), "pinned") },
	} {
		t.Run(name, func(t *testing.T) {
			fs := afero.NewMemMapFs()
			p := &props.Props{FS: fs, Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", "")}
			writeLocalSource(t, fs, "/tmpl", map[string]string{"EXTRA.md": "extra"})
			writeLocalSource(t, fs, "/more", map[string]string{"MORE.md": "more"})

			g := New(p, &Config{Path: "/work", Overwrite: "allow"})
			g.withTemplateClone(func(req cloneRequest) (cloneResult, error) {
				writeLocalSource(t, fs, req.TargetDir, map[string]string{"SECURITY.md": "secure"})

				return cloneResult{ResolvedSHA: "a1b2c3d4e5f600112233445566778899aabbccdd"}, nil
			})
			require.NoError(t, g.GenerateSkeleton(context.Background(), SkeletonConfig{
				Name: "mytool", Repo: "acme/mytool", Host: "github.com", Path: "/work",
				Templates: []TemplateSource{
					{Type: TemplateSourceLocal, Location: "/tmpl", Name: "house"},
					{Type: TemplateSourceGit, Location: "acme/templates", Name: "pinned", Ref: "main"},
				},
			}))

			manifest := ManifestPathFor("/work")
			content, err := afero.ReadFile(fs, manifest)
			require.NoError(t, err)
			require.NoError(t, afero.WriteFile(fs, manifest, append([]byte("# the author's own note\n"), content...), DefaultFileMode))

			before := treeOf(t, fs)

			t.Setenv("XDG_CACHE_HOME", t.TempDir())

			offline := New(p, &Config{Path: "/work", Overwrite: "allow"})
			offline.withTemplateClone(func(cloneRequest) (cloneResult, error) {
				return cloneResult{}, errors.New("no route to host")
			})

			require.ErrorContains(t, change(offline), "no route to host")
			assert.Equal(t, before, treeOf(t, fs))
		})
	}
}

// Once the files are written, a failed check leaves the manifest describing
// them: taking the change back out would disown what is on disk.
func TestTemplateManage_AnUnverifiedChangeIsKept(t *testing.T) {
	t.Setenv(SkipLintEnv, "")

	project, p := projectInGit(t)
	source := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "EXTRA.md"), []byte("extra"), DefaultFileMode))

	unverified := func() *Generator {
		g := quietGenerator(p, project)
		g.runCommand = func(context.Context, string, string, ...string) ([]byte, error) {
			return nil, errors.New("would not build")
		}

		return g
	}

	manifest := func() *Manifest {
		m, err := DecodeManifestFile(p.FS, ManifestPathFor(project))
		require.NoError(t, err)

		return m
	}

	require.ErrorIs(t, unverified().AddTemplateSource(context.Background(),
		TemplateSource{Type: TemplateSourceLocal, Location: source, Name: "house"}), ErrProjectNotVerified)
	assert.FileExists(t, filepath.Join(project, "EXTRA.md"))
	require.Len(t, manifest().Properties.Templates, 1)
	assert.Contains(t, manifest().Hashes, "EXTRA.md")

	require.ErrorIs(t, unverified().RemoveTemplateSource(context.Background(), "house"), ErrProjectNotVerified)
	assert.Empty(t, manifest().Properties.Templates)
	assert.NotContains(t, manifest().Hashes, "EXTRA.md")
}
