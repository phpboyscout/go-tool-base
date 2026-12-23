package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const gitDirPerm = 0o750

// ProjectDir is an empty repository root outside any temporary directory,
// where t.TempDir would put it and a project-local config file is never read.
func ProjectDir(t *testing.T) string {
	t.Helper()

	cwd, err := os.Getwd()
	require.NoError(t, err)

	if strings.HasPrefix(cwd, os.TempDir()+string(filepath.Separator)) {
		t.Skip("the checkout is in a temporary directory, where no project-local config file is read")
	}

	dir, err := os.MkdirTemp(cwd, ".projectdir-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".git"), gitDirPerm))

	return dir
}

// SystemTempDir is an empty directory under os.TempDir. t.TempDir may be
// elsewhere, since it follows GOTMPDIR.
func SystemTempDir(t *testing.T) string {
	t.Helper()

	dir, err := os.MkdirTemp(os.TempDir(), "gtb-test-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	return dir
}
