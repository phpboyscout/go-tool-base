//go:build unix && !linux

package pluginhost

import "gitlab.com/phpboyscout/go/errors"

// errNoMemoryCopy: macOS refused to run a plugin by descriptor (spec 0223
// D48), so outside Linux the copy is always a file.
var errNoMemoryCopy = errors.NewSentinel("gtb.pluginhost.no_memory_copy",
	"this system runs no plugin from memory")

func memoryCopy([]byte) (string, func(), error) {
	return "", nil, errNoMemoryCopy
}

// hideHostEnviron has nothing to do outside Linux, where no /proc exposes
// the host's environment to another process of its user.
func hideHostEnviron() {}
