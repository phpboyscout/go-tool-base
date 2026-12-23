package pluginhost

import (
	"context"
	"io"

	"google.golang.org/protobuf/proto"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// withCommand gives desc the one command every definition needs, for a test
// about the rest of it.
func withCommand(desc *pluginv1.DescribeResponse) *pluginv1.DescribeResponse {
	if desc.GetRoot() != nil {
		return desc
	}

	out := proto.CloneOf(desc)
	out.Root = &pluginv1.Command{Name: "noddy", Commands: []*pluginv1.Command{{Name: "echo", Runnable: true}}}

	return out
}

// checkAtTrust is trust's check of desc.
func checkAtTrust(desc *pluginv1.DescribeResponse) error {
	return (&Host{}).checkDefinition("noddy", withCommand(desc), nil)
}

// checkedPayload builds the payload as Run does, once the definition passes.
func (h *Host) checkedPayload(ctx context.Context, stderr io.Writer, name string, desc *pluginv1.DescribeResponse, record Record) ([]byte, error) {
	if err := h.checkDefinition(name, withCommand(desc), record.ApprovedSecrets); err != nil {
		return nil, err
	}

	return h.payload(ctx, stderr, name, desc, record)
}
