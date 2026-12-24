package setup

import "github.com/spf13/cobra"

// MCPExposure is a command's own decision about the MCP tool surface. It
// mirrors the generator manifest's mcp_enabled *bool: nil↔Inherit,
// true↔Exposed, false↔Excluded. Only Exposed puts a command on the surface.
// A subcommand never inherits a parent's Exposed. A parent's Excluded keeps off
// only the framework's defaults beneath it (spec 0232 D1, D7).
//
// Exposure is build-time only: the decision is baked into the binary as a
// command annotation, so the surface is fixed and auditable in the shipped
// binary.
type MCPExposure uint8

const (
	// MCPExposureInherit means the command states no decision, so it is off.
	MCPExposureInherit MCPExposure = iota
	// MCPExposureExposed means the command is on the MCP surface.
	MCPExposureExposed
	// MCPExposureExcluded means the author decided the command is off. It also
	// keeps the framework's defaults beneath the command off.
	MCPExposureExcluded
)

// MCPExposureAnnotation is the cobra.Command.Annotations key [IncludeInMCP],
// [IncludeInMCPByDefault] and [ExcludeFromMCP] stamp. It mirrors
// [FeatureAnnotation].
const MCPExposureAnnotation = "gtb.mcp.exposure"

const (
	mcpExposureValueExposed  = "exposed"
	mcpExposureValueDefault  = "default"
	mcpExposureValueExcluded = "excluded"
)

// mcpExposureContradictedAnnotation marks a command its author both excluded
// and included, whichever call came first.
const mcpExposureContradictedAnnotation = "gtb.mcp.exposure_contradicted"

// MCPKeptOffAnnotation is the cobra.Command.Annotations key [KeepOffMCP]
// stamps.
const MCPKeptOffAnnotation = "gtb.mcp.kept_off"

// MCPExposureFromBool maps a tri-state *bool (the manifest/CLI representation)
// to the enum: nil→Inherit, true→Exposed, false→Excluded.
func MCPExposureFromBool(b *bool) MCPExposure {
	switch {
	case b == nil:
		return MCPExposureInherit
	case *b:
		return MCPExposureExposed
	default:
		return MCPExposureExcluded
	}
}

// ExcludeFromMCP keeps cmd off the MCP tool surface, and the framework's
// defaults beneath it, such as `config get` beneath `config`. A subcommand with
// its own [IncludeInMCP], or on the tool's enable list, stays on; the withhold
// list covers those too. Returns cmd for chaining.
func ExcludeFromMCP(cmd *Command) *Command {
	return stampMCPExposure(cmd, mcpExposureValueExcluded)
}

// IncludeInMCP puts cmd on the MCP tool surface when the mcp feature is
// linked. It covers cmd alone, never its subcommands. [ExcludeFromMCP] on the
// same command wins. Returns cmd for chaining.
func IncludeInMCP(cmd *Command) *Command {
	return stampMCPExposure(cmd, mcpExposureValueExposed)
}

// IncludeInMCPByDefault is [IncludeInMCP] for a command supplied to other
// people's tools, as the framework's built-ins are: [ExcludeFromMCP] on cmd or
// any ancestor turns it off. Returns cmd for chaining.
func IncludeInMCPByDefault(cmd *Command) *Command {
	return stampMCPExposure(cmd, mcpExposureValueDefault)
}

// stampMCPExposure records value under [MCPExposureAnnotation]. An author's
// decision replaces a default, and an exclusion is never replaced.
func stampMCPExposure(cmd *Command, value string) *Command {
	if cmd == nil || cmd.Command == nil {
		return cmd
	}

	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	was := cmd.Annotations[MCPExposureAnnotation]

	if contradicts(was, value) {
		cmd.Annotations[mcpExposureContradictedAnnotation] = "true"
	}

	if was == mcpExposureValueExcluded || (was == mcpExposureValueExposed && value == mcpExposureValueDefault) {
		return cmd
	}

	cmd.Annotations[MCPExposureAnnotation] = value

	return cmd
}

func contradicts(was, value string) bool {
	return (was == mcpExposureValueExcluded && value == mcpExposureValueExposed) ||
		(was == mcpExposureValueExposed && value == mcpExposureValueExcluded)
}

// MCPExposureOf returns cmd's own decision, a default counting as
// [MCPExposureExposed]. It reads no ancestor, so use [IsExposedToMCP] for
// whether the command is on the surface. Nil-safe.
func MCPExposureOf(cmd *cobra.Command) MCPExposure {
	if cmd == nil {
		return MCPExposureInherit
	}

	switch cmd.Annotations[MCPExposureAnnotation] {
	case mcpExposureValueExposed, mcpExposureValueDefault:
		return MCPExposureExposed
	case mcpExposureValueExcluded:
		return MCPExposureExcluded
	default:
		return MCPExposureInherit
	}
}

// IsExposedToMCP reports whether cmd's own enable puts it on the surface. No
// enable is inherited, and a default gives way to an excluded ancestor. The
// tool's enable and withhold lists are applied by pkg/mcp, which reads them
// from props. Nil-safe.
func IsExposedToMCP(cmd *cobra.Command) bool {
	if MCPExposureOf(cmd) != MCPExposureExposed {
		return false
	}

	if cmd.Annotations[MCPExposureAnnotation] != mcpExposureValueDefault {
		return true
	}

	for parent := cmd.Parent(); parent != nil; parent = parent.Parent() {
		if MCPExposureOf(parent) == MCPExposureExcluded {
			return false
		}
	}

	return true
}

// IsMCPExposureContradicted reports whether cmd was given both
// [ExcludeFromMCP] and [IncludeInMCP]. It is off. Nil-safe.
func IsMCPExposureContradicted(cmd *cobra.Command) bool {
	return cmd != nil && cmd.Annotations[mcpExposureContradictedAnnotation] == "true"
}

// KeepOffMCP keeps cmd and every command beneath it off the MCP surface,
// whatever their own enables or the tool's enable list say. The plugin host
// stamps it on its commands, whose trees an author cannot vouch for
// (spec 0232 D10). Returns cmd for chaining; nil-safe.
func KeepOffMCP(cmd *cobra.Command) *cobra.Command {
	if cmd == nil {
		return nil
	}

	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	cmd.Annotations[MCPKeptOffAnnotation] = "true"

	return cmd
}

// IsKeptOffMCP reports whether cmd, or an ancestor, was stamped by
// [KeepOffMCP]. Nil-safe.
func IsKeptOffMCP(cmd *cobra.Command) bool {
	for ; cmd != nil; cmd = cmd.Parent() {
		if cmd.Annotations[MCPKeptOffAnnotation] == "true" {
			return true
		}
	}

	return false
}
