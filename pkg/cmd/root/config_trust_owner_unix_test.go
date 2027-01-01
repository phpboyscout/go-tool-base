//go:build unix

package root

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
)

// strangersFs reports theirs as another user's file.
type strangersFs struct {
	afero.Fs
	theirs string
}

type strangersInfo struct{ fs.FileInfo }

func (strangersInfo) Sys() any { return &syscall.Stat_t{Uid: 424242} }

func (f strangersFs) Stat(name string) (fs.FileInfo, error) {
	info, err := f.Fs.Stat(name)
	if err == nil && name == f.theirs {
		return strangersInfo{FileInfo: info}, nil
	}

	return info, err
}

// Another user's project file is ignored until it's trusted, and that warning
// also says to run config trust (#401).
func TestConfigTrust_SaysNothingOfIgnoringTheFileItTrusts(t *testing.T) {
	for name, tc := range map[string]struct {
		args   []string
		warned bool
	}{
		"the discovered file":     {args: []string{"config", "trust"}},
		"the same file by name":   {args: []string{"config", "trust", "./.mytool.yaml"}},
		"another file":            {args: []string{"config", "trust", "other.yaml"}, warned: true},
		"listing trusted files":   {args: []string{"config", "trust", "--list"}, warned: true},
		"a command that reads it": {args: []string{"version"}, warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("CI", "true")

			dir := testutil.ProjectDir(t)
			for _, file := range []string{".mytool.yaml", "other.yaml"} {
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte("log:\n  level: info\n"), 0o600))
			}

			t.Chdir(dir)

			log := logger.NewBuffer()
			props := trustProps(log)
			props.FS = strangersFs{Fs: props.FS, theirs: filepath.Join(dir, ".mytool.yaml")}

			cmd := NewCmdRoot(props)
			cmd.SetArgs(tc.args)
			require.NoError(t, cmd.Execute())

			assert.Equal(t, tc.warned, log.Contains("ignoring a project-local config file: it belongs to user 424242"))
		})
	}
}
