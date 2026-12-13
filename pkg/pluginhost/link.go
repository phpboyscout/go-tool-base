package pluginhost

import (
	"log/slog"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// Feature is the feature this import declares: props.PluginsCmd, kept there
// as the ID so a main that names it links nothing.
const Feature = props.PluginsCmd

// PackagePath is this package's import path, the ConstPackage the descriptor
// carries: for a link, the package to blank-import.
const PackagePath = "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"

// ErrLaunchUnavailable is a plugin that passed every check, on a host that
// cannot launch one yet.
var ErrLaunchUnavailable = errors.NewSentinel("gtb.pluginhost.launch_unavailable",
	"this build of the tool checks plugins but cannot launch them yet")

func init() {
	props.RegisterFeature(props.FeatureDescriptor{
		ID:           Feature,
		ConstName:    "Feature",
		ConstPackage: PackagePath,
		Kind:         props.KindLink,
		Default:      true,
	})

	setup.RegisterRootCommands(Feature, func(p *props.Props) *setup.Command { return NewHost(p).Command() })
	setup.RegisterDiscoveredCommands(Feature, func(p *props.Props) []*setup.Command { return NewHost(p).PluginCommands() })
	setup.RegisterChecks(Feature, []setup.CheckProvider{func(p *props.Props) []setup.CheckFunc { return NewHost(p).Checks() }})
}

// PluginCommands is a command for each plugin in the plugin directory. A
// plugin is listed even when it would be refused, and is checked only when it
// is used (spec 0223 D25, D30). Each is kept off the MCP surface (D51).
func (h *Host) PluginCommands() []*setup.Command {
	found, err := h.Discover()
	if err != nil {
		h.Logger.Warn("plugins could not be listed", slog.String("dir", h.PluginDir()), slog.String("error", err.Error()))

		return nil
	}

	cmds := make([]*setup.Command, 0, len(found.Plugins))
	for _, plugin := range found.Plugins {
		cmds = append(cmds, pluginCommand(h, plugin.Name))
	}

	return cmds
}

func pluginCommand(host *Host, name string) *setup.Command {
	cmd := &cobra.Command{
		Use:                name,
		Short:              "Plugin " + name,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := host.Prepare(cmd.Context(), name); err != nil {
				return err
			}

			return errors.Wrap(ErrLaunchUnavailable, name)
		},
	}

	return setup.ExcludeFromMCP(setup.Wrap(Feature, cmd))
}
