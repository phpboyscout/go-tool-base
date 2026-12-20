package pluginhost

import (
	"context"
	"encoding/json"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/encoding/protojson"
)

// describeInto records what the plugin describes on its trust record: its
// command tree (spec 0223 D45), and the config keys and secrets it asks for,
// which trusting it approves (D35). A platform that cannot launch a plugin
// records the digest alone.
func (h *Host) describeInto(ctx context.Context, record *Record, p Prepared) error {
	desc, err := h.describeFn()(ctx, p)
	if err != nil || desc == nil {
		return err
	}

	if err := refuseForeignSecrets(p.Plugin.Name, desc.GetSecrets()); err != nil {
		return err
	}

	if err := refuseConfigKeys(p.Plugin.Name, describedMessage(desc), desc.GetConfigKeys(), desc.GetSecrets()); err != nil {
		return err
	}

	if err := checkFlagTree(p.Plugin.Name, desc.GetRoot()); err != nil {
		return err
	}

	tree, err := treeOf(desc.GetRoot())
	if err != nil {
		return errors.Wrapf(err, "recording %s's commands", p.Plugin.Name)
	}

	keys := make([]string, 0, len(desc.GetConfigKeys()))
	for _, k := range desc.GetConfigKeys() {
		keys = append(keys, k.GetKey())
	}

	record.Tree = tree
	record.ApprovedSecrets = desc.GetSecrets()
	record.ApprovedKeys = keys

	return nil
}

// describeFn is how the host asks a plugin what it offers: by launching it,
// unless a test replaced that.
func (h *Host) describeFn() func(context.Context, Prepared) (*pluginv1.DescribeResponse, error) {
	if h.describer != nil {
		return h.describer
	}

	return h.describe
}

// treeOf is root in the form a trust file holds: protobuf's JSON mapping.
func treeOf(root *pluginv1.Command) (map[string]any, error) {
	data, err := protojson.Marshal(root)
	if err != nil {
		return nil, err
	}

	var tree map[string]any

	return tree, json.Unmarshal(data, &tree)
}

// CachedTree is the command tree the record holds, or nil when there is none
// (spec 0223 D45).
func (r Record) CachedTree() (*pluginv1.Command, error) {
	if len(r.Tree) == 0 {
		return nil, nil
	}

	data, err := json.Marshal(r.Tree)
	if err != nil {
		return nil, err
	}

	root := &pluginv1.Command{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(data, root); err != nil {
		return nil, errors.Wrap(err, "reading the cached command tree")
	}

	return root, nil
}
