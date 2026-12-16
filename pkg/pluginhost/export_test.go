package pluginhost

import (
	"context"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// SkipDescribe makes Trust record no description, for a plugin that is bytes
// which cannot run.
func SkipDescribe(h *Host) {
	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) { return nil, nil }
}
