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

// DescribeAs makes Trust record desc, as if the plugin had described itself.
func DescribeAs(h *Host, desc *pluginv1.DescribeResponse) {
	h.describer = func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) { return desc, nil }
}
