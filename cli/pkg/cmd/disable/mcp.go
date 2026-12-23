package disable

import (
	"github.com/spf13/cobra"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

type disableMCPOptions struct {
	icmd.MCPCommandOptions
}

// NewCmdDisableMCP returns the dual-purpose `gtb disable mcp` subcommand. With
// no arguments it turns the mcp feature off. With slash-separated command paths
// it takes each of those commands off the MCP tool surface (spec 0232 D5). The
// commands stay runnable on the CLI.
func NewCmdDisableMCP(p *props.Props) *setup.Command {
	opts := disableMCPOptions{}

	cmd := &cobra.Command{
		Use:   "mcp [command-path...]",
		Short: "Disable the mcp feature, or withhold specific commands from MCP",
		Long: `Disable MCP at one of two levels.

With no arguments, turn off the mcp feature (the MCP server subsystem).

With one or more slash-separated command paths (e.g. 'post' or 'doctor'), take
each of those commands off the MCP tool surface, so 'mcp tools' and 'mcp start'
omit them. The commands stay runnable on the CLI. Turning a command off leaves
the commands beneath it as they are, and the run names any that stay on.

A command gtb generated records mcp_enabled: false, and its cmd.go is
re-rendered without setup.IncludeInMCP. A command whose cmd.go a .gtb/ignore
rule covers is refused and nothing changes: take the rule away, or take the
marker out by hand. A cmd.go you edited and keep records the decision without
applying it, and the run fails: --overwrite allow replaces it.

A built-in the tool enables by default (such as 'doctor') goes on
properties.mcp.withhold, which covers everything beneath it, so it is refused
while a command beneath it is enabled. A built-in on properties.mcp.enable comes
off it. Any other path, such as a command attached from a module, goes on the
withhold list unless the enable list was what put it on. gtb cannot see an
attached command from the project, so confirm with '<tool> mcp tools' after the
next build. A listed path that names no command stops the tool's MCP server
from starting, so a typo is caught on the first run.

--subtree applies the change to every command beneath each path as well, as the
project has them when it runs. A command added beneath it later is off until
someone enables it.`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return icmd.RunMCPCommand(cmd, p, opts.MCPCommandOptions, args, false)
		},
	}

	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	cmd.Flags().StringVar(&opts.Overwrite, "overwrite", "ask", icmd.OverwriteUsage)
	cmd.Flags().BoolVar(&opts.Subtree, "subtree", false, "Apply the change to every command beneath each path too")

	return setup.Wrap("", cmd)
}
