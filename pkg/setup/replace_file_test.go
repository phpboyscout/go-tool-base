package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// trustedPair is a home whose trust store holds kept, and a second file to
// trust.
func trustedPair(t *testing.T) (tool props.Tool, kept, other string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	tool = props.Tool{Name: "mytool"}
	dir := t.TempDir()
	kept, other = filepath.Join(dir, "kept.yaml"), filepath.Join(dir, "other.yaml")
	require.NoError(t, os.WriteFile(kept, []byte("a: 1\n"), 0o600))
	require.NoError(t, os.WriteFile(other, []byte("b: 1\n"), 0o600))
	require.NoError(t, TrustProjectConfig(afero.NewOsFs(), tool, kept))

	return tool, kept, other
}

func TestTrustStore_AReaderNeverSeesHalfAWrite(t *testing.T) {
	tool, kept, other := trustedPair(t)
	fs := afero.NewOsFs()
	done := make(chan error, 1)

	go func() {
		for range 300 {
			if err := TrustProjectConfig(fs, tool, other); err != nil {
				done <- err

				return
			}
		}

		done <- nil
	}()

	for {
		trusted, err := IsProjectConfigTrusted(fs, tool, kept)
		require.NoError(t, err)
		require.True(t, trusted, "a reader lost a record that was never removed")

		select {
		case err := <-done:
			require.NoError(t, err)

			return
		default:
		}
	}
}

func TestTrustStore_AFailedWriteKeepsTheOtherRecords(t *testing.T) {
	for name, fs := range map[string]failingFs{
		"while writing":   {Fs: afero.NewOsFs(), failWrite: true},
		"while syncing":   {Fs: afero.NewOsFs(), failSync: true},
		"while closing":   {Fs: afero.NewOsFs(), failClose: true},
		"while replacing": {Fs: afero.NewOsFs(), failRename: true},
	} {
		t.Run(name, func(t *testing.T) {
			tool, kept, other := trustedPair(t)

			require.ErrorContains(t, TrustProjectConfig(fs, tool, other), "writing trust store")

			trusted, err := IsProjectConfigTrusted(fs, tool, kept)
			require.NoError(t, err)
			assert.True(t, trusted)

			entries, err := os.ReadDir(filepath.Dir(trustStorePath(tool)))
			require.NoError(t, err)
			assert.Len(t, entries, 1, "a temporary file was left behind")
		})
	}
}

func TestReplaceFile_KeepsASymbolicLink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target, link := filepath.Join(dir, "dotfiles", "store.yaml"), filepath.Join(dir, "store.yaml")
	require.NoError(t, os.Mkdir(filepath.Dir(target), 0o700))
	require.NoError(t, os.WriteFile(target, []byte("old"), 0o644))

	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	require.NoError(t, replaceFile(afero.NewOsFs(), link, []byte("new")))

	got, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)

	info, err = os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(filePermTrust), info.Mode().Perm())
}

// The dotfiles case: the link is made before the file it names.
func TestReplaceFile_CreatesWhatADanglingLinkNames(t *testing.T) {
	t.Parallel()

	for name, link := range map[string]func(dir string) (first, second string){
		"absolute":       func(dir string) (string, string) { return filepath.Join(dir, "dotfiles", "store.yaml"), "" },
		"relative":       func(string) (string, string) { return filepath.Join("dotfiles", "store.yaml"), "" },
		"through a link": func(string) (string, string) { return "between.yaml", filepath.Join("dotfiles", "store.yaml") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(dir, "dotfiles"), 0o700))

			path := filepath.Join(dir, "store.yaml")
			first, second := link(dir)

			if err := os.Symlink(first, path); err != nil {
				t.Skipf("no symbolic links here: %v", err)
			}

			if second != "" {
				require.NoError(t, os.Symlink(second, filepath.Join(dir, first)))
			}

			require.NoError(t, replaceFile(afero.NewOsFs(), path, []byte("new")))

			got, err := os.ReadFile(filepath.Join(dir, "dotfiles", "store.yaml"))
			require.NoError(t, err)
			assert.Equal(t, "new", string(got))

			info, err := os.Lstat(path)
			require.NoError(t, err)
			assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link was replaced by a file")
		})
	}
}

func TestReplaceFile_ALinkThatGoesRoundIsAnError(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "store.yaml")
	if err := os.Symlink("store.yaml", path); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	require.Error(t, replaceFile(afero.NewOsFs(), path, []byte("new")))

	info, err := os.Lstat(path)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link was replaced by a file")
}

func TestReplaceFile_TwoWritersNeverShareATemporaryFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "store.yaml")
	contents := []string{strings.Repeat("a", 4096), strings.Repeat("b", 64)}
	done := make(chan error, len(contents))

	for _, content := range contents {
		go func() {
			var err error
			for range 300 {
				err = errors.Join(err, replaceFile(afero.NewOsFs(), path, []byte(content)))
			}

			done <- err
		}()
	}

	for range contents {
		require.NoError(t, <-done)
	}

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, contents, string(got), "the two writes were mixed")
}

// A relative link starts from the directory it is really in.
func TestReplaceFile_FollowsARelativeLinkInALinkedDirectory(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dotfiles", "mytool"), 0o700))

	if err := os.Symlink(filepath.Join("dotfiles", "mytool"), filepath.Join(dir, "config")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}

	path := filepath.Join(dir, "config", "store.yaml")
	require.NoError(t, os.Symlink(filepath.Join("..", "shared.yaml"), path))
	require.NoError(t, replaceFile(afero.NewOsFs(), path, []byte("new")))

	got, err := os.ReadFile(filepath.Join(dir, "dotfiles", "shared.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))
}
