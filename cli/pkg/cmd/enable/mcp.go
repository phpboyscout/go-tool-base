package enable

import (
	"github.com/spf13/cobra"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

type enableMCPOptions struct {
	icmd.MCPCommandOptions
}

// NewCmdEnableMCP returns the dual-purpose `gtb enable mcp` subcommand. With no
// arguments it turns the mcp feature on. With slash-separated command paths it
// puts each of those commands on the MCP tool surface (spec 0232 D5).
func NewCmdEnableMCP(p *props.Props) *setup.Command {
	opts := enableMCPOptions{}

	cmd := &cobra.Command{
		Use:   "mcp [command-path...]",
		Short: "Enable the mcp feature, or expose specific commands as MCP tools",
		Long: `Enable MCP at one of two levels.

With no arguments, turn on the mcp feature (the MCP server subsystem).

With one or more slash-separated command paths (e.g. 'post' or 'config/set'),
put each of those commands on the MCP tool surface. A command is on the surface
only when it is enabled, and enabling one covers it alone, not the commands
beneath it.

A command gtb generated records mcp_enabled: true and has its cmd.go re-rendered
to carry setup.IncludeInMCP. A command whose cmd.go a .gtb/ignore rule covers is
refused and nothing changes: take the rule away, or add the marker by hand. A
cmd.go you edited and keep records the decision without applying it, and the run
fails: --overwrite allow replaces it.

Any other path goes on properties.mcp.enable, and comes off
properties.mcp.withhold if it was there. A built-in of a feature the project
does not select is refused. A path under a command still on the withhold list is
refused, because that list covers everything beneath a command.

--subtree applies the change to every command beneath each path as well, as the
project has them when it runs. A command added beneath it later is off until
someone enables it.`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return icmd.RunMCPCommand(cmd, p, opts.MCPCommandOptions, args, true)
		},
	}

	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	cmd.Flags().StringVar(&opts.Overwrite, "overwrite", "ask", icmd.OverwriteUsage)
	cmd.Flags().BoolVar(&opts.Subtree, "subtree", false, "Apply the change to every command beneath each path too")

	return setup.Wrap("", cmd)
}
