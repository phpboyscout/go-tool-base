//go:build unix

package pluginhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/plugin"
)

func TestNewRunDir_IsPrivateAndSweepsOnlyDeadHosts(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	uid := os.Getuid()

	dead := filepath.Join(root, runDirPrefix("tool")+strconv.Itoa(deadPID(t))+"-1")
	alive := filepath.Join(root, runDirPrefix("tool")+"1-1")
	other := filepath.Join(root, runDirPrefix("othertool")+strconv.Itoa(deadPID(t))+"-1")
	unrelated := filepath.Join(root, "tool-plugin-notapid")

	for _, d := range []string{dead, alive, other, unrelated} {
		require.NoError(t, os.Mkdir(d, 0o700))
	}

	dir, err := newRunDir(root, "tool", uid, nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	info, err := os.Stat(dir.path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())

	assert.NoDirExists(t, dead, "a dead host's directory is swept (spec 0223 D24)")
	assert.DirExists(t, alive, "pid 1 is alive")
	assert.DirExists(t, other, "another tool's directory is not this host's to sweep")
	assert.DirExists(t, unrelated)

	require.NoError(t, dir.Close())
	assert.NoDirExists(t, dir.path)
}

// deadPID is the pid of a process that has exited.
func deadPID(t *testing.T) int {
	t.Helper()

	cmd := exec.Command("true")
	require.NoError(t, cmd.Run())

	return cmd.Process.Pid
}

func TestPluginEnv_IsBuiltNotInherited(t *testing.T) {
	t.Parallel()

	host := map[string]string{
		"PATH": "/usr/bin", "LANG": "en_GB.UTF-8", "TZ": "",
		"AWS_SECRET_ACCESS_KEY": "s3cret", "HTTPS_PROXY": "http://proxy.internal:3128", "HOME": "/home/me",
	}

	env := pluginEnv(func(k string) string { return host[k] }, "/run/dir", "unix", "/run/dir/s")

	assert.ElementsMatch(t, []string{
		"PATH=/usr/bin", "LANG=en_GB.UTF-8",
		"HOME=/run/dir", "TMPDIR=/run/dir",
		plugin.EnvProtocols + "=1", plugin.EnvTransport + "=unix", plugin.EnvAddress + "=/run/dir/s",
	}, env, "nothing else of the host's reaches the plugin (spec 0223 D64, D66)")

	stdio := pluginEnv(func(string) string { return "" }, "/run/dir", "stdio", "")
	assert.NotContains(t, stdio, plugin.EnvAddress+"=")
}

func TestStartPrivateCopy_RunsTheBytesItWasGiven(t *testing.T) {
	t.Parallel()

	self, err := os.Executable()
	require.NoError(t, err)

	binary, err := os.ReadFile(self)
	require.NoError(t, err)

	dir, err := newRunDir(t.TempDir(), "tool", os.Getuid(), nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	var ran string

	release, err := startPrivateCopy(binary, dir, "plugin", func(path string) error {
		ran = path

		cmd := exec.Command(path, "-test.run=^TestPrivateCopyHelper$")
		cmd.Env = append(os.Environ(), privateCopyHelperEnv+"=1")
		out, err := cmd.Output()
		assert.Contains(t, string(out), "ran from the private copy")

		return err
	})
	require.NoError(t, err)

	if runtime.GOOS == "linux" {
		assert.Contains(t, ran, "/proc/self/fd/", "Linux runs a sealed memory file (spec 0223 D48)")
	} else {
		assert.Equal(t, dir.join("plugin"), ran)
	}

	release()
}

func TestStartPrivateCopy_FallsBackToAFileWhenMemoryIsRefused(t *testing.T) {
	t.Parallel()

	dir, err := newRunDir(t.TempDir(), "tool", os.Getuid(), nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	var tried []string

	release, err := startPrivateCopy([]byte("bytes"), dir, "plugin", func(path string) error {
		tried = append(tried, path)
		if path != dir.join("plugin") {
			return os.ErrPermission
		}

		return nil
	})
	require.NoError(t, err)

	assert.Equal(t, dir.join("plugin"), tried[len(tried)-1])

	got, err := os.ReadFile(dir.join("plugin"))
	require.NoError(t, err)
	assert.Equal(t, []byte("bytes"), got)

	release()
	require.NoError(t, dir.Close())
	assert.NoFileExists(t, dir.join("plugin"), "the copy goes with the run directory")
}

func TestStartPrivateCopy_ReportsAStartThatFailsForAnotherReason(t *testing.T) {
	t.Parallel()

	dir, err := newRunDir(t.TempDir(), "tool", os.Getuid(), nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	boom := os.ErrDeadlineExceeded

	_, err = startPrivateCopy([]byte("bytes"), dir, "plugin", func(string) error { return boom })
	require.ErrorIs(t, err, boom)
	assert.NoFileExists(t, dir.join("plugin"))
}

const privateCopyHelperEnv = "GTB_PRIVATE_COPY_HELPER"

// TestPrivateCopyHelper is the program the private copy test runs: this test
// binary, started from its copy.
func TestPrivateCopyHelper(t *testing.T) {
	if os.Getenv(privateCopyHelperEnv) != "1" {
		t.Skip("run by TestStartPrivateCopy_RunsTheBytesItWasGiven")
	}

	_, _ = os.Stdout.WriteString("ran from the private copy\n")
}
