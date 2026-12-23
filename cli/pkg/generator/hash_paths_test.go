package generator

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

func TestDecodeManifest_HashPaths(t *testing.T) {
	t.Parallel()

	for _, layout := range []string{
		"hashes:\n  %q: aa\n",
		"properties:\n  templates:\n    - name: set\n      hashes:\n        %q: aa\n",
		"commands:\n  - name: one\n    commands:\n      - name: two\n        hashes:\n          %q: aa\n",
	} {
		for key, valid := range map[string]bool{
			"cmd.go":                    true,
			".github/workflows/ci.yaml": true,
			"docs/..notes.md":           true,
			"../outside.txt":            false,
			".github/../../outside.txt": false,
			".github/../inside.txt":     false,
			"./cmd.go":                  false,
			"docs//index.md":            false,
			"/etc/hosts":                false,
			"..":                        false,
			".":                         false,
			"":                          false,
		} {
			_, err := decodeManifest([]byte(fmt.Sprintf(layout, key)))
			if valid {
				require.NoError(t, err, key)
			} else {
				require.ErrorIs(t, err, ErrInvalidInput, "%q", key)
			}
		}
	}

	_, err := decodeManifest([]byte(`hashes: {'.github\..\..\outside.txt': aa}`))
	require.ErrorIs(t, err, ErrInvalidInput, "a path recorded on Windows is read with its separators replaced")
}

// projectReplacingCI is a project whose template source replaces the GitHub CI
// files, with key recorded in the manifest, beside a file outside the project.
func projectReplacingCI(t *testing.T, key string) (g *Generator, project, outside string, logs *bytes.Buffer) {
	t.Helper()

	logs = &bytes.Buffer{}
	p := &props.Props{FS: afero.NewOsFs(), Logger: slog.New(slog.NewTextHandler(logs, nil)), Version: version.NewInfo("v1.0.0", "", "")}
	dir := t.TempDir()
	project = filepath.Join(dir, "project")
	seedProject(t, p.FS, project, "mytool")
	writeLocalSource(t, p.FS, filepath.Join(dir, "set"), map[string]string{templateDescriptorName: "contract: 1\nreplaces: [github-ci]\n"})

	outside = filepath.Join(dir, "other", "kept.txt")
	require.NoError(t, os.MkdirAll(filepath.Dir(outside), 0o755))
	require.NoError(t, os.WriteFile(outside, []byte("keep"), 0o600))

	m, err := DecodeManifestFile(p.FS, ManifestPathFor(project))
	require.NoError(t, err)

	m.Hashes = map[string]string{key: calculateHash([]byte("keep"))}
	m.Properties.Templates = []TemplateSource{{Type: TemplateSourceLocal, Name: "set", Location: filepath.Join(dir, "set")}}
	require.NoError(t, EncodeManifestFile(p.FS, ManifestPathFor(project), m))

	return quietGenerator(p, project), project, outside, logs
}

func TestRegenerateProject_RefusesAHashPathOutsideTheProject(t *testing.T) {
	t.Parallel()

	g, _, outside, _ := projectReplacingCI(t, ".github/../../other/kept.txt")

	require.ErrorIs(t, g.RegenerateProject(context.Background()), ErrInvalidInput)
	assert.FileExists(t, outside)
}

func TestRegenerateProject_LeavesAReplacedFileBehindALinkedFolder(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege on Windows")
	}

	for name, tt := range map[string]struct{ key, link string }{
		"the file's own folder": {key: ".github/linked/kept.txt", link: ".github/linked"},
		"a folder further up":   {key: ".github/workflows/kept.txt", link: ".github"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, project, outside, logs := projectReplacingCI(t, tt.key)
			link := filepath.Join(project, filepath.FromSlash(tt.link))

			// What the key names, once the link is followed.
			below, err := filepath.Rel(filepath.FromSlash(tt.link), filepath.FromSlash(tt.key))
			require.NoError(t, err)

			target := filepath.Join(filepath.Dir(outside), below)
			require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
			require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))

			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(filepath.Dir(outside), link))

			require.NoError(t, g.RegenerateProject(context.Background()))
			assert.FileExists(t, target)
			assert.Contains(t, logs.String(), "one of its folders is a symbolic link")
		})
	}
}

func TestRegenerateProject_RemovesAReplacedFile(t *testing.T) {
	t.Parallel()

	g, project, _, _ := projectReplacingCI(t, ".github/workflows/old.yaml")
	old := filepath.Join(project, ".github", "workflows", "old.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(old), 0o755))
	require.NoError(t, os.WriteFile(old, []byte("keep"), 0o600))

	require.NoError(t, g.RegenerateProject(context.Background()))
	assert.NoFileExists(t, old)
}
