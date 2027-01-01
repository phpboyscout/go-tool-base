package setup

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// MCPFlagWithheldAnnotation is the pflag.Flag.Annotations key
// [WithholdFlagFromMCP] stamps.
const MCPFlagWithheldAnnotation = "gtb.mcp.withheld"

// mcpFlagsNotFoundAnnotation is the cobra.Command.Annotations key holding the
// names [WithholdFlagFromMCP] was given that the command does not declare.
const mcpFlagsNotFoundAnnotation = "gtb.mcp.withheld_not_found"

const mcpFlagsNotFoundSeparator = "\n"

// WithholdFlagFromMCP keeps one flag cmd declares off the MCP surface, so no
// client sees it or can send it, and leaves the command line alone. A
// persistent flag is withheld from every command beneath cmd too. Call it after
// the flag is defined; nothing puts a withheld flag back.
//
// A name cmd does not declare itself guards nothing, so the tool's MCP server
// refuses to start and names it (spec 0228 D2). The rest of the tool runs.
func WithholdFlagFromMCP(cmd *cobra.Command, name string) {
	if cmd == nil {
		return
	}

	// LocalFlags leaves out what cmd inherits, which Flags holds once parsed.
	flag := cmd.LocalFlags().Lookup(name)
	if flag == nil {
		if cmd.Annotations == nil {
			cmd.Annotations = map[string]string{}
		}

		cmd.Annotations[mcpFlagsNotFoundAnnotation] = strings.Join(append(MCPFlagsNotFound(cmd), name), mcpFlagsNotFoundSeparator)

		return
	}

	if flag.Annotations == nil {
		flag.Annotations = map[string][]string{}
	}

	flag.Annotations[MCPFlagWithheldAnnotation] = []string{"true"}
}

// MCPFlagsNotFound returns the names [WithholdFlagFromMCP] was given for cmd
// that cmd did not declare. Nil-safe.
func MCPFlagsNotFound(cmd *cobra.Command) []string {
	if cmd == nil {
		return nil
	}

	names, found := cmd.Annotations[mcpFlagsNotFoundAnnotation]
	if !found {
		return nil
	}

	return strings.Split(names, mcpFlagsNotFoundSeparator)
}

// IsFlagWithheldFromMCP reports whether flag was stamped by
// [WithholdFlagFromMCP]. Nil-safe.
func IsFlagWithheldFromMCP(flag *pflag.Flag) bool {
	return flag != nil && len(flag.Annotations[MCPFlagWithheldAnnotation]) > 0
}
