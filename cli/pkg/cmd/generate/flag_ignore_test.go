package generate

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// add-flag saves the manifest before it renders cmd.go, so it has to know the
// ignore rules first.
func TestAddFlag_AnIgnoreFileItCannotReadChangesNothing(t *testing.T) {
	t.Parallel()

	for name, breakIgnore := range map[string]func(t *testing.T, path string){
		"a link to nothing": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "gone"), path))
		},
		"a link to a folder": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(t.TempDir(), path))
		},
		"a link to itself": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.Symlink(path, path))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			for file, content := range map[string]string{
				"go.mod":                "module example.com/test-project\n",
				"pkg/cmd/deploy/cmd.go": "package deploy\n",
				".gtb/manifest.yaml":    "properties:\n  name: test-project\nversion:\n  gtb: v1.0.0\ncommands:\n- name: deploy\n  description: Deploy\n",
			} {
				require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte(content), 0o600))
			}

			breakIgnore(t, filepath.Join(root, ".gtb", "ignore"))

			before := projectFiles(t, root)

			opts := AddFlagOptions{CommandName: "deploy", FlagName: "verbose", FlagType: "bool", Description: "Verbose", Path: root}
			err := opts.Run(context.Background(), &props.Props{
				FS: afero.NewOsFs(), Logger: logger.NewNoop(), Version: version.NewInfo("v1.0.0", "", ""),
			})

			require.ErrorContains(t, err, ".gtb/ignore could not be read")
			assert.Equal(t, before, projectFiles(t, root), "the manifest included")
		})
	}
}

func projectFiles(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}
	project := os.DirFS(root)

	require.NoError(t, fs.WalkDir(project, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}

		content, err := fs.ReadFile(project, path)
		files[path] = string(content)

		return err
	}))

	return files
}
