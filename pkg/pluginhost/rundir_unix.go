//go:build unix

package pluginhost

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

// runDir is one launch's private directory (spec 0223 D11, D64): it holds the
// socket, is the plugin's HOME and TMPDIR, and holds the plugin's copy where
// it cannot run from memory. Only the host's user can enter it.
type runDir struct {
	path string
}

// runDirPrefix starts every run directory's name. The host's pid follows it,
// so a later run can tell a dead host's directory from a live one's.
func runDirPrefix(tool string) string {
	return tool + "-plugin-"
}

// newRunDir sweeps the directories dead hosts left behind (D24), then makes
// this run's under root.
func newRunDir(root, tool string, uid int) (runDir, error) {
	sweepRunDirs(root, tool, uid)

	path, err := os.MkdirTemp(root, runDirPrefix(tool)+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return runDir{}, errors.Wrap(err, "creating the plugin's run directory")
	}

	// MkdirTemp already makes it 0700; the umask cannot widen it, but say so.
	if err := os.Chmod(path, userDirPerm); err != nil {
		_ = os.RemoveAll(path)

		return runDir{}, errors.Wrap(err, "restricting the plugin's run directory")
	}

	return runDir{path: path}, nil
}

func (d runDir) join(name string) string { return filepath.Join(d.path, name) }

// Close removes the directory and whatever the plugin left in it.
func (d runDir) Close() error {
	return os.RemoveAll(d.path)
}

// sweepRunDirs removes the run directories under root that this user's dead
// hosts left behind. A directory it cannot judge is left alone.
func sweepRunDirs(root, tool string, uid int) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}

	prefix := runDirPrefix(tool)

	for _, e := range entries {
		pid, ok := runDirPID(e.Name(), prefix)
		if !ok || pid == os.Getpid() || processAlive(pid) {
			continue
		}

		path := filepath.Join(root, e.Name())
		if ownedDir(path, uid) {
			_ = os.RemoveAll(path)
		}
	}
}

func runDirPID(name, prefix string) (int, bool) {
	rest, ok := strings.CutPrefix(name, prefix)
	if !ok {
		return 0, false
	}

	digits, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}

	pid, err := strconv.Atoi(digits)

	return pid, err == nil && pid > 0
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)

	return err == nil || errors.Is(err, syscall.EPERM)
}

func ownedDir(path string, uid int) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}

	stat, ok := info.Sys().(*syscall.Stat_t)

	return ok && int(stat.Uid) == uid
}
