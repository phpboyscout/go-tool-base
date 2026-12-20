//go:build unix

package pluginhost

import (
	"fmt"
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// The describe a system trust makes runs the plugin as the named user, never
// as root (spec 0223 D55). Only root can start a process as someone else.
func TestDescribe_RunsThePluginAsTheNamedUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("starting a plugin as another user needs root")
	}

	as, err := LookupRunAs("nobody")
	require.NoError(t, err)

	h, p := testLaunchHost(t, "1.2.3")
	// The plugin, as nobody, has to reach its run directory under the root.
	require.NoError(t, os.Chmod(h.RunRoot, 0o711))

	p.RunAs = &as

	desc, err := h.describe(t.Context(), p)
	require.NoError(t, err)

	var whoami string

	for _, c := range desc.GetRoot().GetCommands() {
		if c.GetName() == "whoami" {
			whoami = c.GetShort()
		}
	}

	require.Equal(t, fmt.Sprintf("uid=%d gid=%d", as.UID, as.GID), whoami)
}

// Where the system refuses to run a memory file, the plugin runs from a copy
// in its run directory, which both have to be the named user's.
func TestRunDir_IsTheNamedUsers(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("giving a file to another user needs root")
	}

	as, err := LookupRunAs("nobody")
	require.NoError(t, err)

	dir, err := newRunDir(t.TempDir(), "tool", 0, &as)
	require.NoError(t, err)

	t.Cleanup(func() { _ = dir.Close() })

	path, err := fileCopy([]byte("#!/bin/sh\n"), dir, "plugin")
	require.NoError(t, err)

	for _, p := range []string{dir.path, path} {
		info, err := os.Stat(p)
		require.NoError(t, err)

		stat := info.Sys().(*syscall.Stat_t)
		require.Equal(t, [2]uint32{as.UID, as.GID}, [2]uint32{stat.Uid, stat.Gid}, p)
	}
}
