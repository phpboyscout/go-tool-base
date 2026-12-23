//go:build unix || windows

package pluginhost

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gitlab.com/phpboyscout/go/errors"
)

// runDir is one launch's private directory (spec 0223 D11, D64): it holds the
// socket, is the plugin's HOME and TMPDIR, and holds the plugin's copy where
// it cannot run from memory. Only the host's user can enter it.
type runDir struct {
	path  string
	owner *RunAs
}

// runDirPrefix starts every run directory's name. The host's pid follows it,
// so a later run can tell a dead host's directory from a live one's.
func runDirPrefix(tool string) string {
	return tool + "-plugin-"
}

// newRunDir sweeps the directories dead hosts left behind (D24), then makes
// this run's under root, owned by owner where one is named, so a plugin run as
// that user can make its socket there (D55).
func newRunDir(root, tool string, uid int, owner *RunAs) (runDir, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return runDir{}, errors.Wrap(err, "locating the plugin's run directory")
	}

	sweepRunDirs(root, tool, uid)

	path, err := os.MkdirTemp(root, runDirPrefix(tool)+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return runDir{}, errors.Wrap(err, "creating the plugin's run directory")
	}

	// MkdirTemp already makes it 0700; the umask cannot widen it, but say so.
	// Windows ignores the mode, so it also gets an access list.
	if err := os.Chmod(path, userDirPerm); err != nil {
		_ = os.RemoveAll(path)

		return runDir{}, errors.Wrap(err, "restricting the plugin run directory")
	}

	if err := restrictRunDir(path); err != nil {
		_ = os.RemoveAll(path)

		return runDir{}, errors.Wrap(err, "restricting the plugin's run directory")
	}

	dir := runDir{path: path, owner: owner}
	if err := dir.giveToOwner(path); err != nil {
		_ = os.RemoveAll(path)

		return runDir{}, err
	}

	return dir, nil
}

func (d runDir) join(name string) string { return filepath.Join(d.path, name) }

// Close removes the directory and whatever the plugin left in it.
func (d runDir) Close() error {
	return retryRemoval(func() error { return os.RemoveAll(d.path) }, removalRefusedForNow, removalRetryLimit)
}

const (
	removalRetryLimit = 2 * time.Second
	removalRetryPoll  = 20 * time.Millisecond
)

// retryRemoval runs remove until it succeeds, fails for good, or limit
// passes while transient still says its refusal may clear.
func retryRemoval(remove func() error, transient func(error) bool, limit time.Duration) error {
	deadline := time.Now().Add(limit)

	for {
		err := remove()
		if err == nil || !transient(err) || time.Now().After(deadline) {
			return err
		}

		time.Sleep(removalRetryPoll)
	}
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
