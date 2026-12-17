//go:build !unix && !windows

package pluginhost

import (
	"context"
	"io"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// Run reports that this platform cannot launch a plugin: spec 0223 covers
// Linux, macOS and Windows.
func (h *Host) Run(_ context.Context, p Prepared, _ []string, _, _ io.Writer) error {
	return errors.Wrap(ErrLaunchUnavailable, p.Plugin.Name)
}

// describe has nothing to launch here, so trust records the digest alone.
func (h *Host) describe(context.Context, Prepared) (*pluginv1.DescribeResponse, error) {
	return nil, nil
}
