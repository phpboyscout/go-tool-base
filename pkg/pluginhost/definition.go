package pluginhost

import (
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// ErrPluginDefinition is a plugin whose description of itself breaks the rules
// go/plugin sets for one, or that declares a flag the tool takes for itself
// (spec 0223 D80).
var ErrPluginDefinition = errors.NewSentinel("gtb.pluginhost.plugin_definition", "the plugin's definition is not valid")

// checkDefinition refuses a described plugin the host cannot run safely, at
// trust and again before each run. approved is the secrets a trust record
// holds, which are kept out of the config as the plugin's own list is.
func (h *Host) checkDefinition(name string, desc *pluginv1.DescribeResponse, approved []string) error {
	checked := proto.CloneOf(desc)

	for _, secret := range approved {
		if !slices.Contains(checked.GetSecrets(), secret) {
			checked.Secrets = append(checked.Secrets, secret)
		}
	}

	if err := plugin.CheckDefinition(name, checked); err != nil {
		return errors.WithHint(errors.Wrapf(ErrPluginDefinition, "%s: %s", name, trimKind(err, plugin.ErrInvalidPlugin)),
			"The plugin's author must fix it. Validate in go/plugin reports the same problems.")
	}

	if err := h.refuseToolFlags(name, desc.GetRoot(), name); err != nil {
		return err
	}

	return refuseHostCredentials(name, desc)
}

// refuseToolFlags refuses a flag the tool adds to all its commands, as
// splitHostFlags would take it out of the plugin's command line.
func (h *Host) refuseToolFlags(name string, c *pluginv1.Command, path string) error {
	if h.toolFlags == nil {
		return nil
	}

	for _, f := range c.GetFlags() {
		for _, spelt := range []string{"--" + f.GetName(), "-" + f.GetShorthand()} {
			if hostFlag(h.toolFlags, spelt) == nil {
				continue
			}

			return errors.WithHintf(errors.Wrapf(ErrPluginDefinition, "%s: the command %q has the flag %s, which %s takes for itself", name, path, spelt, h.Tool.Name),
				"%s adds %s to every command, so the plugin would never see it. The plugin's author must rename the flag.", h.Tool.Name, spelt)
		}
	}

	for _, sub := range c.GetCommands() {
		if err := h.refuseToolFlags(name, sub, path+" "+sub.GetName()); err != nil {
			return err
		}
	}

	return nil
}

// trimKind is err's text without the name of the kind it wraps.
func trimKind(err, kind error) string {
	return strings.TrimPrefix(err.Error(), kind.Error()+": ")
}
