//go:build windows

package pluginhost

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"

	"gitlab.com/phpboyscout/go/plugin"
)

func TestPluginEnv_IsBuiltNotInheritedOnWindows(t *testing.T) {
	t.Parallel()

	host := map[string]string{
		"PATH": `C:\Windows\system32`, "SystemRoot": `C:\Windows`, "ComSpec": `C:\Windows\system32\cmd.exe`,
		"USERPROFILE": `C:\Users\me`, "APPDATA": `C:\Users\me\AppData\Roaming`, "AWS_SECRET_ACCESS_KEY": "s3cret",
	}

	env := pluginEnv(func(k string) string { return host[k] }, `C:\run`, "tcp", "127.0.0.1:1")

	assert.ElementsMatch(t, []string{
		`PATH=C:\Windows\system32`, `SystemRoot=C:\Windows`, `ComSpec=C:\Windows\system32\cmd.exe`,
		`TEMP=C:\run`, `TMP=C:\run`, `USERPROFILE=C:\run`,
		plugin.EnvTransport + "=tcp", plugin.EnvAddress + "=127.0.0.1:1",
	}, env, "nothing else of the host's reaches the plugin (spec 0223 D64)")
}

func TestNewRunDir_GrantsTheUserAloneAndInheritsNothing(t *testing.T) {
	t.Parallel()

	dir, err := newRunDir(t.TempDir(), "tool", 0, nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	sd, err := windows.GetNamedSecurityInfo(dir.path, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	require.NoError(t, err)

	control, _, err := sd.Control()
	require.NoError(t, err)
	assert.NotZero(t, control&windows.SE_DACL_PROTECTED, "D24: the list inherits nothing from TEMP")

	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)

	owner, _, err := sd.Owner()
	require.NoError(t, err)
	assert.True(t, owner.Equals(user.User.Sid))

	dacl, _, err := sd.DACL()
	require.NoError(t, err)
	require.EqualValues(t, 1, dacl.AceCount)

	var ace *windows.ACCESS_ALLOWED_ACE
	require.NoError(t, windows.GetAce(dacl, 0, &ace))
	assert.True(t, (*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(user.User.Sid))

	assert.True(t, ownedDir(dir.path, 0))
}

func TestStartPrivateCopy_HoldsTheCopyWhileItRuns(t *testing.T) {
	t.Parallel()

	dir, err := newRunDir(t.TempDir(), "tool", 0, nil)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	var copied string

	release, err := startPrivateCopy([]byte("MZ"), dir, "noddy", func(path string) error {
		copied = path

		return nil
	})
	require.NoError(t, err)

	require.Error(t, os.WriteFile(copied, []byte("evil"), 0o600), "D48: the held copy refuses a write")
	require.Error(t, os.Rename(copied, copied+".old"), "D48: and a rename")
	require.Error(t, os.Remove(copied), "D48: and a delete")

	release()

	assert.NoError(t, os.Remove(copied), "the copy is let go once the plugin has exited")
}

func TestHasDownloadedMark_ReadsTheZone(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		stream string
		marked bool
	}{
		{"internet", "[ZoneTransfer]\r\nZoneId=3\r\n", true},
		{"restricted", "[ZoneTransfer]\r\nZoneId=4\r\nHostUrl=https://example.invalid/\r\n", true},
		{"intranet", "[ZoneTransfer]\r\nZoneId=1\r\n", false},
		{"no zone", "[ZoneTransfer]\r\n", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "tool-heavy.exe")
			require.NoError(t, os.WriteFile(path, []byte("MZ"), 0o600))
			require.NoError(t, os.WriteFile(path+":Zone.Identifier", []byte(tc.stream), 0o600))

			marked, err := hasDownloadedMark(path)
			require.NoError(t, err)
			assert.Equal(t, tc.marked, marked)
		})
	}

	path := filepath.Join(t.TempDir(), "tool-built.exe")
	require.NoError(t, os.WriteFile(path, []byte("MZ"), 0o600))

	marked, err := hasDownloadedMark(path)
	require.NoError(t, err)
	assert.False(t, marked, "a file built here carries no mark")
}

func TestProcessAlive_ReadsTheExitCode(t *testing.T) {
	t.Parallel()

	assert.True(t, processAlive(os.Getpid()))
	assert.False(t, processAlive(0x7ffffff0), "no such process")
}
