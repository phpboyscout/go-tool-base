package pluginhost

import (
	"path/filepath"

	"gitlab.com/phpboyscout/go/errors"
)

// checkOwnership refuses path, or any directory above it after symlinks are
// resolved, that is owned by someone other than the running user or root, or
// that anyone else can write (spec 0223 D16, D27). A directory above path may
// let others add entries, as /tmp does, so long as they cannot replace ours.
// path itself may not, since an entry added to the plugin directory is a
// plugin.
func checkOwnership(path string, uid int) error {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "resolving %s: %v", path, err)
	}

	if err := checkOneOwner(resolved, uid, true); err != nil {
		return err
	}

	for p := resolved; filepath.Dir(p) != p; {
		p = filepath.Dir(p)
		if err := checkOneOwner(p, uid, false); err != nil {
			return err
		}
	}

	return nil
}
