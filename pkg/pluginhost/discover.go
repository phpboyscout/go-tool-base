package pluginhost

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
)

// DirName is the plugin directory under the tool's config directory (spec
// 0223 D16).
const DirName = "plugins"

// EntrySuffix marks an entry file: one absolute path to a plugin kept
// elsewhere (spec 0223 D25, D52).
const EntrySuffix = ".path"

// maxEntrySize bounds an entry file, which holds one path.
const maxEntrySize = 4096

var (
	// ErrPluginMissing is an entry file whose target does not exist.
	ErrPluginMissing = errors.NewSentinel("gtb.pluginhost.plugin_missing",
		"the plugin is missing")
	// ErrPluginRefused is a plugin file, entry file or directory on either path
	// that the host will not run from (spec 0223 D16, D27, D52).
	ErrPluginRefused = errors.NewSentinel("gtb.pluginhost.plugin_refused",
		"the plugin cannot be run from where it is")
)

// Plugin is one plugin found in the plugin directory. A plugin with a Problem
// stays listed and fails only when used (spec 0223 D30).
type Plugin struct {
	Name string
	// Target is the executable that runs.
	Target string
	// Entry is the entry file that named Target, when there is one.
	Entry   string
	Problem error
	// checked is Target with its links resolved, the file the checks ran on.
	// The host reads it, and never Target, so a link repointed after the
	// checks cannot hand it other bytes (#294).
	checked string
}

// Found is what a scan of the plugin directory found.
type Found struct {
	Plugins []Plugin
	// Ignored names the files that look like plugins of this tool but carry no
	// usable plugin name.
	Ignored []string
}

// Discover lists the plugins in dir for tool. A plugin is the file
// <tool>-<name> (with .exe on Windows) or the entry file <tool>-<name>.path.
// Every other file, a plugin's .sig among them, is ignored. A directory that
// does not exist holds no plugins.
func Discover(dir, tool string) (Found, error) {
	return discover(dir, tool, os.Getuid())
}

func discover(dir, tool string, uid int) (Found, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Found{}, nil
	}

	if err != nil {
		return Found{}, errors.Wrapf(err, "reading the plugin directory %s", dir)
	}

	files := map[string][]string{}

	var found Found

	for _, e := range entries {
		name, ok := pluginName(e.Name(), tool)
		if !ok {
			continue
		}

		if !ValidName(name) {
			found.Ignored = append(found.Ignored, e.Name())

			continue
		}

		files[name] = append(files[name], e.Name())
	}

	dirProblem := checkOwnership(dir, uid)

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}

	slices.Sort(names)

	for _, name := range names {
		found.Plugins = append(found.Plugins, resolve(dir, name, files[name], dirProblem, uid))
	}

	return found, nil
}

// pluginName is the plugin a file in the plugin directory names, if any.
func pluginName(file, tool string) (string, bool) {
	rest, ok := strings.CutPrefix(file, tool+"-")
	if !ok {
		return "", false
	}

	if name, ok := strings.CutSuffix(rest, EntrySuffix); ok {
		return name, true
	}

	if runtime.GOOS == "windows" {
		return strings.CutSuffix(rest, ".exe")
	}

	return rest, !strings.Contains(rest, ".")
}

func resolve(dir, name string, files []string, dirProblem error, uid int) Plugin {
	p := Plugin{Name: name}

	switch {
	case dirProblem != nil:
		p.Problem = dirProblem
	case len(files) > 1:
		p.Problem = errors.Wrapf(ErrPluginRefused, "%s and %s both name the plugin %s; remove one", files[0], files[1], name)
	case strings.HasSuffix(files[0], EntrySuffix):
		p.Entry = filepath.Join(dir, files[0])
		p.Target, p.checked, p.Problem = readEntry(p.Entry, uid)
	default:
		p.Target = filepath.Join(dir, files[0])
		p.checked, p.Problem = checkExecutable(p.Target, uid)
	}

	return p
}

// readEntry returns the target an entry file names and the file its checks
// ran on, checked as the plugin itself is (spec 0223 D52).
func readEntry(entry string, uid int) (target, checked string, err error) {
	checkedEntry, err := checkExecutable(entry, uid)
	if err != nil {
		return "", "", err
	}

	f, err := os.Open(checkedEntry)
	if err != nil {
		return "", "", errors.Wrapf(ErrPluginRefused, "reading %s: %v", entry, err)
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxEntrySize+1))
	if err != nil {
		return "", "", errors.Wrapf(ErrPluginRefused, "reading %s: %v", entry, err)
	}

	target = string(bytes.TrimSpace(data))
	if len(data) > maxEntrySize || target == "" || strings.ContainsAny(target, "\r\n") || !filepath.IsAbs(target) {
		return "", "", errors.Wrapf(ErrPluginRefused, "%s must hold one absolute path", entry)
	}

	if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
		return target, "", errors.Wrapf(ErrPluginMissing, "%s names %s, which does not exist", entry, target)
	}

	checked, err = checkExecutable(target, uid)

	return target, checked, err
}

// checkExecutable checks a file and every directory above it after its
// symlinks are resolved, and returns the resolved path: the only one a read
// may use, since a link on the way to it may change after the check.
func checkExecutable(path string, uid int) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.Wrapf(ErrPluginRefused, "resolving %s: %v", path, err)
	}

	if err := checkRegularFile(resolved, uid); err != nil {
		return "", err
	}

	return resolved, checkOwnership(filepath.Dir(resolved), uid)
}

func checkRegularFile(path string, uid int) error {
	info, err := os.Stat(path)
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "%v", err)
	}

	if !info.Mode().IsRegular() {
		return errors.Wrapf(ErrPluginRefused, "%s is not a regular file", path)
	}

	return checkOwnership(path, uid)
}
