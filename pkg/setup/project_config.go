package setup

import (
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/internal/fileowner"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// ProjectConfig is what FindProjectConfig found.
type ProjectConfig struct {
	// Path is the project-local config file to read, or "".
	Path string
	// Ignored are the files passed over on the way, nearest first.
	Ignored []IgnoredProjectConfig
}

// IgnoredProjectConfig is a project-local config file that was found and not
// used.
type IgnoredProjectConfig struct {
	Path   string
	Reason string
	// Trustable reports whether `config trust` would make the file count.
	Trustable bool
}

// FindProjectConfig looks for the tool's project-local config file, ".<tool>.yaml"
// or ".<tool>" plus a linked format's extension, from startDir up to the root
// of the git repository it is in, and returns the one in the nearest directory
// holding any. Outside a repository it looks only in startDir.
//
// A file in a temporary directory is never used. One that belongs to another
// user is used only once it is trusted. Two candidates in one directory are
// refused rather than one picked.
func FindProjectConfig(fs afero.Fs, tool props.Tool, startDir string, codecs []ConfigCodec) (ProjectConfig, error) {
	var result ProjectConfig

	if tool.Name == "" || startDir == "" {
		return result, nil
	}

	names := projectConfigNames(tool.Name, codecs)

	for _, dir := range projectDirs(fs, startDir) {
		var found []string

		for _, name := range names {
			candidate := filepath.Join(dir, name)
			if _, err := fs.Stat(candidate); err != nil {
				continue
			}

			if ignored := ignoredProjectConfig(fs, tool, candidate); ignored != nil {
				result.Ignored = append(result.Ignored, *ignored)

				continue
			}

			found = append(found, candidate)
		}

		if len(found) > 1 {
			return result, errors.WithHint(errors.Wrapf(ErrAmbiguousProjectConfig, "%s", strings.Join(found, " and ")),
				"remove all but one; the tool will not guess which of them you meant")
		}

		if len(found) == 1 {
			result.Path = found[0]

			return result, nil
		}
	}

	return result, nil
}

// projectDirs is startDir and every directory above it up to the one holding
// .git, or startDir alone when none does.
func projectDirs(fs afero.Fs, startDir string) []string {
	var dirs []string

	for dir := startDir; ; {
		dirs = append(dirs, dir)
		if hasGit(fs, dir) {
			return dirs
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return []string{startDir}
		}

		dir = parent
	}
}

// hasGit reports whether dir holds a .git file or directory. One that cannot
// be stat'ed for any reason but absence counts as present.
func hasGit(fs afero.Fs, dir string) bool {
	_, err := fs.Stat(filepath.Join(dir, ".git"))

	return err == nil || (!errors.Is(err, iofs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR))
}

func ignoredProjectConfig(fs afero.Fs, tool props.Tool, path string) *IgnoredProjectConfig {
	if InTempDir(fs, path) {
		return &IgnoredProjectConfig{Path: path, Reason: "it is in a temporary directory"}
	}

	owner, err := fileowner.Other(fs, path)
	if err == nil && owner == "" {
		return nil
	}

	if trusted, terr := IsProjectConfigTrusted(fs, tool, path); terr == nil && trusted {
		return nil
	}

	reason := "it belongs to " + owner
	if err != nil {
		reason = "its owner cannot be read"
	}

	return &IgnoredProjectConfig{Path: path, Reason: reason, Trustable: true}
}

// InTempDir reports whether path is under a directory for temporary files, on
// the path as given or, on the OS filesystem, with symbolic links resolved.
func InTempDir(fs afero.Fs, path string) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}

	paths, roots := []string{path}, tempRoots()

	if _, ok := fs.(*afero.OsFs); ok {
		paths = append(paths, resolveExisting(path))

		for _, root := range roots {
			roots = append(roots, resolveExisting(root))
		}
	}

	for _, root := range roots {
		for _, p := range paths {
			if rel, err := filepath.Rel(root, p); err == nil && filepath.IsLocal(rel) {
				return true
			}
		}
	}

	return false
}

func tempRoots() []string {
	roots := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		roots = append(roots, "/tmp", "/var/tmp")
	}

	return roots
}

func projectConfigNames(toolName string, codecs []ConfigCodec) []string {
	names := []string{"." + toolName + ".yaml"}

	for _, c := range codecs {
		for _, ext := range c.Extensions {
			names = append(names, "."+toolName+ext)
		}
	}

	return names
}
