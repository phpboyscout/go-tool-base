//go:build !unix

package pluginhost

import (
	"context"
	"io"

	"gitlab.com/phpboyscout/go/errors"
)

// Run reports that this platform cannot launch a plugin yet: the Windows
// launch waits on spec 0223 OQ29.
func (h *Host) Run(_ context.Context, p Prepared, _ []string, _, _ io.Writer) error {
	return errors.Wrap(ErrLaunchUnavailable, p.Plugin.Name)
}
