package setup

import "github.com/spf13/cobra"

// MCPExposure is a command's own decision about the MCP tool surface. It
// mirrors the generator manifest's mcp_enabled *bool: nil↔Inherit,
// true↔Exposed, false↔Excluded. Only Exposed puts a command on the surface,
// and no command inherits a parent's decision (spec 0232 D1).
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
	// MCPExposureExcluded means someone decided the command is off. It reads
	// the same as Inherit, and is kept so the manifest's false round-trips.
	MCPExposureExcluded
)

// MCPExposureAnnotation is the cobra.Command.Annotations key [IncludeInMCP]
// stamps. It mirrors [FeatureAnnotation].
const MCPExposureAnnotation = "gtb.mcp.exposure"

const mcpExposureValueExposed = "exposed"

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

// ExcludeFromMCP returns cmd unchanged: a command is off the MCP surface
// unless it is enabled, so there is nothing to exclude.
//
// Deprecated: off is the default since spec 0232. Remove the call.
func ExcludeFromMCP(cmd *Command) *Command {
	return cmd
}

// IncludeInMCP puts cmd on the MCP tool surface when the mcp feature is
// linked. It covers cmd alone, never its subcommands. Returns cmd for
// chaining.
func IncludeInMCP(cmd *Command) *Command {
	return stampMCPExposure(cmd, mcpExposureValueExposed)
}

// stampMCPExposure records value under [MCPExposureAnnotation] on the embedded
// cobra command, initialising the annotation map if needed — exactly as [Wrap]
// stamps [FeatureAnnotation]. A nil *Command or nil embedded command is a no-op.
func stampMCPExposure(cmd *Command, value string) *Command {
	if cmd == nil || cmd.Command == nil {
		return cmd
	}

	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}

	cmd.Annotations[MCPExposureAnnotation] = value

	return cmd
}

// MCPExposureOf returns [MCPExposureExposed] when cmd carries its own enable,
// and [MCPExposureInherit] otherwise. It operates on the raw *cobra.Command
// and is nil-safe.
func MCPExposureOf(cmd *cobra.Command) MCPExposure {
	if cmd != nil && cmd.Annotations[MCPExposureAnnotation] == mcpExposureValueExposed {
		return MCPExposureExposed
	}

	return MCPExposureInherit
}

// IsExposedToMCP reports whether cmd carries its own enable. Nothing is
// inherited from an ancestor. The tool's enable and withhold lists are applied
// by pkg/mcp, which reads them from props. Nil-safe.
func IsExposedToMCP(cmd *cobra.Command) bool {
	return MCPExposureOf(cmd) == MCPExposureExposed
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
