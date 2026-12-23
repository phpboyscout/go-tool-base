package setup_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestFindProjectConfig_StopsAtTheRepositoryRoot(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		dirs  []string
		files []string
		want  string
	}{
		"a file above the repository is not reached": {
			dirs: []string{"/home/me/repo/.git"}, files: []string{"/home/me/.mytool.yaml"},
		},
		"a worktree's .git is a file": {
			files: []string{"/home/me/repo/.git", "/home/me/.mytool.yaml"},
		},
		"the root's own file is found from below": {
			dirs: []string{"/home/me/repo/.git"}, files: []string{"/home/me/repo/.mytool.yaml"}, want: "/home/me/repo/.mytool.yaml",
		},
		"outside a repository a parent is not searched": {
			files: []string{"/home/me/repo/.mytool.yaml"},
		},
		"outside a repository the working directory is": {
			files: []string{"/home/me/repo/sub/.mytool.yaml"}, want: "/home/me/repo/sub/.mytool.yaml",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			require.NoError(t, fs.MkdirAll("/home/me/repo/sub", 0o755))

			for _, d := range tc.dirs {
				require.NoError(t, fs.MkdirAll(d, 0o755))
			}

			for _, f := range tc.files {
				require.NoError(t, afero.WriteFile(fs, f, []byte("a: 1\n"), 0o600))
			}

			got, err := setup.FindProjectConfig(fs, props.Tool{Name: "mytool"}, "/home/me/repo/sub", nil)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Path)
			assert.Empty(t, got.Ignored)
		})
	}
}

func TestFindProjectConfig_NeverReadsATemporaryDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	fs := afero.NewOsFs()
	tool := props.Tool{Name: "mytool"}
	tmp, project := testutil.SystemTempDir(t), testutil.ProjectDir(t)
	inTemp := filepath.Join(tmp, ".mytool.yaml")
	require.NoError(t, os.Mkdir(filepath.Join(tmp, ".git"), 0o700))
	require.NoError(t, os.WriteFile(inTemp, []byte("a: 1\n"), 0o600))
	require.NoError(t, setup.TrustProjectConfig(fs, tool, inTemp))

	dirLink := filepath.Join(project, "tmp")
	require.NoError(t, os.Symlink(tmp, dirLink))
	require.NoError(t, os.Symlink(inTemp, filepath.Join(project, ".mytool.yaml")))

	for name, dir := range map[string]string{
		"a checkout there":           tmp,
		"through a link to it":       dirLink,
		"a file that links to there": project,
	} {
		got, err := setup.FindProjectConfig(fs, tool, dir, nil)
		require.NoError(t, err, name)
		assert.Empty(t, got.Path, name)

		if assert.NotEmpty(t, got.Ignored, name) {
			assert.Equal(t, filepath.Join(dir, ".mytool.yaml"), got.Ignored[0].Path, name)
			assert.False(t, got.Ignored[0].Trustable, name)
		}
	}
}
