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

// PutRecord adds record to the trust file of scope as a trust would.
func PutRecord(h *Host, scope Scope, name string, record Record) error {
	return h.updateTrustFile(scope, func(f *TrustFile) bool {
		f.Put(name, record)

		return true
	})
}
