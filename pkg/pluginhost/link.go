package pluginhost

import (
	"context"
	"log/slog"
	"slices"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// Feature is the feature this import declares. Its ID lives in the feature
// package, so the generator names it without linking the host.
const Feature = feature.ID

// ErrLaunchUnavailable is a plugin that passed every check, on a host that
// cannot launch one: a platform other than Linux, macOS and Windows.
var ErrLaunchUnavailable = errors.NewSentinel("gtb.pluginhost.launch_unavailable",
	"this build of the tool checks plugins but cannot launch them on this platform")

func init() {
	props.RegisterFeature(feature.Descriptor)

	setup.RegisterRootCommands(Feature, func(p *props.Props) *setup.Command { return NewHost(p).Command() })
	setup.RegisterDiscoveredCommands(Feature, func(p *props.Props) []*setup.Command { return NewHost(p).PluginCommands() })
	setup.RegisterUpdateCheckSteps(Feature, func(ctx context.Context, p *props.Props) { NewHost(p).RefreshRevocations(ctx) })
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

// pluginAnnotation marks a command that runs a plugin.
const pluginAnnotation = "gtb.pluginhost.plugin"

func pluginCommand(host *Host, name string) *setup.Command {
	cmd := &cobra.Command{
		Use:                name,
		Short:              "Plugin " + name,
		Annotations:        map[string]string{pluginAnnotation: name},
		DisableFlagParsing: true,
		// Cobra validates args before the root's bootstrap runs, so this is
		// where the tool's own flags are taken out and set, in time for
		// --config to be read.
		Args: func(cmd *cobra.Command, args []string) error {
			hostFlags := cmd.InheritedFlags()
			own, _ := splitHostFlags(hostFlags, args)

			return hostFlags.Parse(own)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			_, args = splitHostFlags(cmd.InheritedFlags(), args)

			host.toolFlags = cmd.Root().PersistentFlags()

			ctx := commandContext(cmd)

			if asked, err := host.helpIfAsked(ctx, name, args, cmd.OutOrStdout()); asked || err != nil {
				return err
			}

			prepared, err := host.Prepare(ctx, name)
			if err != nil {
				return err
			}

			return host.Run(ctx, prepared, args, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}

	cmd.SetHelpFunc(func(c *cobra.Command, _ []string) {
		if err := host.help(commandContext(c), name, nil, c.OutOrStdout()); err != nil {
			c.PrintErrln(err)
		}
	})

	cmd.ValidArgsFunction = func(c *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		_, args = splitHostFlags(c.InheritedFlags(), args)

		return host.complete(name, args, toComplete), cobra.ShellCompDirectiveNoFileComp
	}

	// A plugin's commands come from whichever build is installed, so no
	// author can vouch for them on MCP (spec 0232 D10).
	return setup.Wrap(Feature, setup.KeepOffMCP(cmd))
}

// defaultHelpFlags are the arguments that ask for help under a command whose
// plugin declares neither.
var defaultHelpFlags = []string{"-h", "--help"}

// helpArgs reports whether args ask for help with one of helpFlags before any
// "--", and the arguments before it without the help flag. Cobra finds the
// command they name from the plugin's own flag definitions.
func helpArgs(args, helpFlags []string) ([]string, bool) {
	var (
		rest  []string
		asked bool
	)

	for _, arg := range args {
		switch {
		case arg == "--":
			return rest, asked
		case slices.Contains(helpFlags, arg):
			asked = true
		default:
			rest = append(rest, arg)
		}
	}

	return rest, asked
}

// commandContext is cmd's context, or the background for a command cobra shows
// help for without executing it, whose context is nil.
func commandContext(cmd *cobra.Command) context.Context {
	if ctx := cmd.Context(); ctx != nil {
		return ctx
	}

	return context.Background()
}
