package setup

import (
	"os"
	"path/filepath"

	"github.com/spf13/afero"

	"gitlab.com/phpboyscout/go/errors"
)

// replaceFile puts data at path in one step, readable by its owner only, so
// another process reads the old content or the new and a failed write loses
// nothing. Two processes can still lose each other's change. A path that is a
// symbolic link stays one, and the file it names is replaced.
func replaceFile(fs afero.Fs, path string, data []byte) error {
	if _, ok := fs.(*afero.OsFs); ok {
		resolved, err := resolveLinks(path)
		if err != nil {
			return err
		}

		path = resolved
	}

	// A name of its own, so two processes never write the same temporary file.
	tmp, err := afero.TempFile(fs, filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return errors.Wrap(err, "creating a temporary file")
	}

	_, err = tmp.Write(data)
	if err == nil {
		// Without it, a power cut after the rename can leave an empty file.
		err = tmp.Sync()
	}

	if err = errors.Join(err, tmp.Close()); err == nil {
		err = fs.Rename(tmp.Name(), path)
	}

	if err != nil {
		_ = fs.Remove(tmp.Name())
	}

	return err
}

const maxLinks = 40

// resolveLinks follows path to the file it names. Unlike
// [filepath.EvalSymlinks], that file need not exist yet.
func resolveLinks(path string) (string, error) {
	for range maxLinks {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved, nil
		}

		target, err := os.Readlink(path)
		if err != nil {
			return path, nil //nolint:nilerr // not a link, so path is the file to write
		}

		if !filepath.IsAbs(target) {
			dir, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", errors.Wrapf(err, "following %s", path)
			}

			target = filepath.Join(dir, target)
		}

		path = target
	}

	return "", errors.Newf("%s is a symbolic link that leads nowhere", path)
}
