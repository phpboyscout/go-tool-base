package pluginhost

import (
	"os"
	"strconv"
	"sync"

	"golang.org/x/sys/unix"

	"gitlab.com/phpboyscout/go/errors"
)

const sealed = unix.F_SEAL_SEAL | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_WRITE

// memoryCopy writes binary to a sealed memory file and returns the path that
// runs it. Nothing, the host's own user included, can change it once sealed.
func memoryCopy(binary []byte) (string, func(), error) {
	fd, err := unix.MemfdCreate("plugin", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING|unix.MFD_EXEC)
	if errors.Is(err, unix.EINVAL) {
		// Kernels before 6.3 know no MFD_EXEC, and make every memory file
		// executable anyway.
		fd, err = unix.MemfdCreate("plugin", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	}

	if err != nil {
		return "", nil, errors.Wrap(err, "creating a memory file for the plugin")
	}

	f := os.NewFile(uintptr(fd), "plugin")

	if _, err := f.Write(binary); err != nil {
		_ = f.Close()

		return "", nil, errors.Wrap(err, "copying the plugin to memory")
	}

	if _, err := unix.FcntlInt(f.Fd(), unix.F_ADD_SEALS, sealed); err != nil {
		_ = f.Close()

		return "", nil, errors.Wrap(err, "sealing the plugin's memory file")
	}

	// The child execs this path before its close-on-exec descriptors close,
	// so the path resolves to the copy in the child too.
	return "/proc/self/fd/" + strconv.Itoa(fd), func() { _ = f.Close() }, nil
}

var hideHostEnvironOnce sync.Once

// hideHostEnviron stops a plugin of the same user reading the host's own
// environment through /proc (spec 0223 D64). It holds for the rest of the
// host's life.
func hideHostEnviron() {
	hideHostEnvironOnce.Do(func() {
		_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	})
}
