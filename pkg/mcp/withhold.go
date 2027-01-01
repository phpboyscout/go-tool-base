package mcp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// ErrWithheldPathNotFound reports a path on the tool's MCP withhold list that
// names no command, so it guards nothing (spec 0213 D8).
var ErrWithheldPathNotFound = errors.NewSentinel("gtb.mcp.withheld_path_not_found", "a withheld MCP path names no command")

// ErrEnabledPathNotFound reports a path on the tool's MCP enable list that
// names no command, so the command its author meant to expose is not
// (spec 0232 D4).
var ErrEnabledPathNotFound = errors.NewSentinel("gtb.mcp.enabled_path_not_found", "an enabled MCP path names no command")

// ErrEnabledPathKeptOff reports a path on the tool's MCP enable list that
// names a command kept off MCP, such as a plugin or `plugin trust`, which no
// list can publish (spec 0232 D10).
var ErrEnabledPathKeptOff = errors.NewSentinel("gtb.mcp.enabled_path_kept_off", "an enabled MCP path names a command that is never published")

// ErrEnabledPathExcluded reports a path on the tool's MCP enable list that
// names a command its own code excludes with [setup.ExcludeFromMCP]. The
// exclusion wins (spec 0232 D8).
var ErrEnabledPathExcluded = errors.NewSentinel("gtb.mcp.enabled_path_excluded", "an enabled MCP path names a command the tool excludes")

// ErrWithheldFlagRequired reports a command on MCP that requires a flag marked
// with [setup.WithholdFlagFromMCP]. No client could send it, so every call
// would fail (spec 0228 D9).
var ErrWithheldFlagRequired = errors.NewSentinel("gtb.mcp.withheld_flag_required", "a command on MCP requires a flag that is withheld from it")

// ErrWithheldFlagNotFound reports a name given to [setup.WithholdFlagFromMCP]
// that its command does not declare, so the flag its author meant to withhold
// is still offered (spec 0228 D2).
var ErrWithheldFlagNotFound = errors.NewSentinel("gtb.mcp.withheld_flag_not_found", "a flag to withhold from MCP is not declared by its command")

// servingCommands are the go/mcp subcommands that bind the tree.
var servingCommands = map[string]bool{"start": true, "stream": true, "tools": true}

// withholding reports whether a command's path, or an ancestor's, is listed.
func withholding(list []string) func(*cobra.Command) bool {
	return func(cmd *cobra.Command) bool {
		path := pathFromRoot(cmd)

		return slices.ContainsFunc(list, func(listed string) bool {
			return path == listed || strings.HasPrefix(path, listed+"/")
		})
	}
}

// enabling reports whether a command's own path is listed. Unlike withholding,
// it covers no subcommand.
func enabling(list []string) func(*cobra.Command) bool {
	return func(cmd *cobra.Command) bool {
		return slices.Contains(list, pathFromRoot(cmd))
	}
}

func excluded(cmd *cobra.Command) bool {
	return setup.MCPExposureOf(cmd) == setup.MCPExposureExcluded
}

func pathFromRoot(cmd *cobra.Command) string {
	var segments []string

	for ; cmd.HasParent(); cmd = cmd.Parent() {
		segments = append(segments, cmd.Name())
	}

	slices.Reverse(segments)

	return strings.Join(segments, "/")
}

// guardServing makes a serving subcommand check the list before it runs,
// whichever of Run and RunE go/mcp sets.
func guardServing(p *props.Props, sub *cobra.Command) {
	serve := sub.RunE

	if serve == nil && sub.Run != nil {
		run := sub.Run
		serve = func(cmd *cobra.Command, args []string) error {
			run(cmd, args)

			return nil
		}
	}

	if serve == nil {
		return
	}

	sub.Run = nil
	sub.RunE = refusingStalePaths(p, serve)
}

func refusingStalePaths(p *props.Props, serve func(*cobra.Command, []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		if stale := stalePaths(cmd.Root(), p, p.Tool.MCP.Withhold); len(stale) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrWithheldPathNotFound, "%s", strings.Join(stale, ", ")),
				"%s is built to withhold these from MCP, and a path that names no command withholds nothing. "+
					"Correct a mistyped path in properties.mcp.withhold, or remove it, then rebuild. "+
					"If a feature that is off adds the command, as ai adds docs/ask, keep the path and turn the feature on: "+
					"removing it would let the command be exposed once the feature is on.", p.Tool.Name)
		}

		if stale := stalePaths(cmd.Root(), p, p.Tool.MCP.Enable); len(stale) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrEnabledPathNotFound, "%s", strings.Join(stale, ", ")),
				"%s is built to expose these over MCP, and a path that names no command exposes nothing. "+
					"Correct a mistyped path in properties.mcp.enable, or take it off with `gtb disable mcp <path>`, then rebuild.",
				p.Tool.Name)
		}

		if kept := pathsNaming(cmd.Root(), p.Tool.MCP.Enable, setup.IsKeptOffMCP); len(kept) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrEnabledPathKeptOff, "%s", strings.Join(kept, ", ")),
				"%s never publishes plugins or the plugin command over MCP, because an author cannot vouch for what a plugin's build will offer. "+
					"Take the path off with `gtb disable mcp <path>`, then rebuild.",
				p.Tool.Name)
		}

		if off := pathsNaming(cmd.Root(), p.Tool.MCP.Enable, excluded); len(off) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrEnabledPathExcluded, "%s", strings.Join(off, ", ")),
				"%s enables these for MCP by path, and its code excludes them with setup.ExcludeFromMCP. "+
					"Remove the ExcludeFromMCP call, or take the path off with `gtb disable mcp <path>`, then rebuild.",
				p.Tool.Name)
		}

		if missing := withheldFlagsNotFound(cmd.Root()); len(missing) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrWithheldFlagNotFound, "%s", strings.Join(missing, ", ")),
				"%s marks these flags with setup.WithholdFlagFromMCP, and a name its command does not declare withholds nothing. "+
					"Correct the name, make the call after the flag is defined, or make it on the command that declares the flag, then rebuild. "+
					"Every other command still works.",
				p.Tool.Name)
		}

		if required := requiredWithheldFlags(cmd.Root(), exposing(p)); len(required) > 0 {
			return errors.WithHintf(errors.Wrapf(ErrWithheldFlagRequired, "%s", strings.Join(required, ", ")),
				"%s withholds these flags from MCP with setup.WithholdFlagFromMCP, and no client can call a command without a flag it requires. "+
					"Make the flag optional, or take the command off MCP, then rebuild.",
				p.Tool.Name)
		}

		if both := contradicted(cmd.Root()); len(both) > 0 {
			p.Logger.Warn(fmt.Sprintf("Off MCP, because the code calls both setup.ExcludeFromMCP and setup.IncludeInMCP on: %s. Remove one of the calls.",
				strings.Join(both, ", ")))
		}

		return serve(cmd, args)
	}
}

// pathsNaming returns the paths on list whose command matches.
func pathsNaming(root *cobra.Command, list []string, matches func(*cobra.Command) bool) []string {
	var named []string

	for _, path := range list {
		if cmd := commandBeneath(root, strings.Split(path, "/")); cmd != nil && matches(cmd) {
			named = append(named, path)
		}
	}

	return named
}

// withheldFlagsNotFound returns, as "command --flag", every name marked on cmd
// or a command beneath it that the command does not declare.
func withheldFlagsNotFound(cmd *cobra.Command) []string {
	names := setup.MCPFlagsNotFound(cmd)
	found := make([]string, 0, len(names))

	for _, name := range names {
		found = append(found, cmd.CommandPath()+" --"+name)
	}

	for _, child := range cmd.Commands() {
		found = append(found, withheldFlagsNotFound(child)...)
	}

	return found
}

// requiredWithheldFlags returns, as "path --flag", every marked flag that an
// exposed command beneath cmd requires. Cobra keeps no such record for a flag
// group such as MarkFlagsOneRequired, so those are not found.
func requiredWithheldFlags(cmd *cobra.Command, exposed func(*cobra.Command) bool) []string {
	var found []string

	for _, child := range cmd.Commands() {
		if exposed(child) {
			visit := func(flag *pflag.Flag) {
				if _, required := flag.Annotations[cobra.BashCompOneRequiredFlag]; required && setup.IsFlagWithheldFromMCP(flag) {
					found = append(found, pathFromRoot(child)+" --"+flag.Name)
				}
			}

			child.LocalFlags().VisitAll(visit)
			child.InheritedFlags().VisitAll(visit)
		}

		found = append(found, requiredWithheldFlags(child, exposed)...)
	}

	return found
}

// contradicted returns the paths beneath cmd that are both excluded and
// included in code.
func contradicted(cmd *cobra.Command) []string {
	var paths []string

	for _, child := range cmd.Commands() {
		if setup.IsMCPExposureContradicted(child) {
			paths = append(paths, pathFromRoot(child))
		}

		paths = append(paths, contradicted(child)...)
	}

	return paths
}

// stalePaths returns the paths on list that name no command under root. A path
// whose first segment is absent because its feature is off is left out: the
// root registers nothing for it. A deeper command a feature adds cannot be
// traced to it, so it is reported (spec 0213 D8).
func stalePaths(root *cobra.Command, p *props.Props, list []string) []string {
	var stale []string

	for _, path := range list {
		segments := strings.Split(path, "/")

		if namesACommand(root, segments) {
			continue
		}

		if !namesACommand(root, segments[:1]) && isFeatureThatIsOff(p, segments[0]) {
			continue
		}

		stale = append(stale, path)
	}

	return stale
}

func namesACommand(cmd *cobra.Command, segments []string) bool {
	return commandBeneath(cmd, segments) != nil
}

func commandBeneath(cmd *cobra.Command, segments []string) *cobra.Command {
	for _, name := range segments {
		children := cmd.Commands()

		child := slices.IndexFunc(children, func(c *cobra.Command) bool { return c.Name() == name })
		if child < 0 {
			return nil
		}

		cmd = children[child]
	}

	return cmd
}

// isFeatureThatIsOff takes a feature's ID to be its root command's name, which
// holds for every built-in. One named otherwise reads as stale while it is off.
func isFeatureThatIsOff(p *props.Props, name string) bool {
	set := p.GetFeatures()

	for _, descriptor := range set.Descriptors() {
		if id := descriptor.FeatureID(); string(id) == name {
			return !set.Enabled(id)
		}
	}

	return false
}
