package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// MCPCommandOptions are the flags `gtb enable mcp` and `gtb disable mcp` share.
type MCPCommandOptions struct {
	// Path is the project root.
	Path string
	// Overwrite says what to do with a generated file edited by hand.
	Overwrite string
	// Subtree applies the change to every command beneath each path too.
	Subtree bool
}

// ErrSubtreeWithoutPaths is --subtree on a feature toggle, which names no command.
var ErrSubtreeWithoutPaths = errors.NewSentinel("gtb.cmd.subtree_without_paths",
	"--subtree needs a command path")

// RunMCPCommand implements the dual behaviour of `gtb enable/disable mcp`:
//
//   - With no command-path arguments it toggles the mcp FEATURE (the MCP server
//     subsystem) via RunFeatureToggle.
//   - With one or more slash-separated command paths it puts those commands on
//     the MCP surface, or takes them off (spec 0232 D5).
//
// enable selects on (true) or off (false) for both behaviours. --subtree only
// means something for paths, so the feature toggle refuses it.
func RunMCPCommand(cmd *cobra.Command, p *props.Props, opts MCPCommandOptions, commandPaths []string, enable bool) error {
	if len(commandPaths) == 0 {
		if opts.Subtree {
			return ErrSubtreeWithoutPaths
		}

		return RunFeatureToggle(cmd, p, FeatureToggleOptions{Path: opts.Path, Overwrite: opts.Overwrite}, []string{"mcp"}, enable)
	}

	gen, err := NewGenerator(p, ResolveProjectPath(p, opts.Path), opts.Overwrite)
	if err != nil {
		return err
	}

	report, err := gen.SetMCPExposure(cmd.Context(), commandPaths, enable, generator.MCPExposureOptions{Subtree: opts.Subtree})
	if err != nil && !errors.Is(err, generator.ErrCommandFileKept) {
		return err
	}

	ReportMCPExposure(p, report, enable)

	return err
}

// ReportMCPExposure logs what a change to the MCP surface did, as gtb enable
// mcp and gtb disable mcp report it.
func ReportMCPExposure(p *props.Props, report generator.MCPExposureReport, enable bool) {
	surface, unchanged := "taken off", "Already off"
	if enable {
		surface, unchanged = "put on", "Already on, nothing to change"
	}

	if changed := len(report.Commands) + len(report.Listed); changed > 0 {
		p.Logger.Info(fmt.Sprintf("%d command(s) %s the MCP tool surface (still runnable on the CLI).", changed, surface))
	}

	// gtb cannot see a built-in or attached command from the project, so the
	// built tool's own listing is the audit (spec 0213 D9).
	if len(report.Listed) > 0 {
		p.Logger.Info(fmt.Sprintf("Changed by path: %s. Rebuild, then confirm with `%s mcp tools`.",
			strings.Join(report.Listed, ", "), report.Tool))
	}

	if len(report.Unseen) > 0 {
		p.Logger.Warn(fmt.Sprintf("gtb cannot find %s in this project or among the framework's commands. "+
			"The setting is recorded. If the built tool has no command at that path, its `%s mcp` commands refuse to start, so check the spelling.",
			strings.Join(report.Unseen, ", "), report.Tool))
	}

	if len(report.Unchanged) > 0 {
		p.Logger.Info(fmt.Sprintf("%s: %s.", unchanged, strings.Join(report.Unchanged, ", ")))
	}

	if len(report.Groups) > 0 {
		p.Logger.Warn(fmt.Sprintf("%s only group(s) other commands and are never served, so nothing changed for them. Name their commands, or add --subtree.",
			strings.Join(report.Groups, ", ")))
	}

	if len(report.StillExposed) > 0 {
		p.Logger.Warn(fmt.Sprintf("Turning a command off leaves the commands beneath it as they are. Still on: %s. Add --subtree to turn them off too.",
			strings.Join(report.StillExposed, ", ")))
	}
}
