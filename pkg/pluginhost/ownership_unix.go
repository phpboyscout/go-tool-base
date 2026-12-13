//go:build unix

package pluginhost

import (
	"io/fs"
	"os"
	"syscall"

	"gitlab.com/phpboyscout/go/errors"
)

func checkOneOwner(path string, uid int, strict bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return errors.Wrapf(ErrPluginRefused, "%v", err)
	}

	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.Wrapf(ErrPluginRefused, "%s: its owner cannot be read", path)
	}

	owner := int(stat.Uid)
	if owner != uid && owner != 0 {
		return errors.WithHint(errors.Wrapf(ErrPluginRefused, "%s is owned by user %d", path, owner),
			"A plugin, and every directory above it, must be owned by you or root.")
	}

	if info.Mode().Perm()&0o022 == 0 || (!strict && rootStickyDir(info, owner)) {
		return nil
	}

	return errors.WithHint(errors.Wrapf(ErrPluginRefused, "%s can be written by other users", path),
		"Remove group and other write permission, for example with chmod go-w.")
}

// rootStickyDir is a directory like /tmp: others can add entries to it but
// cannot replace or remove ours, so it is safe above a path we own.
func rootStickyDir(info fs.FileInfo, owner int) bool {
	return info.IsDir() && owner == 0 && info.Mode()&fs.ModeSticky != 0
}
