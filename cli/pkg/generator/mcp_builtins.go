package generator

import (
	"fmt"
	"slices"
	"strings"
)

// BuiltinMCPCommand is a framework command an author can put on, or take off,
// a tool's MCP surface. gtb cannot see a built-in from inside a project, so it
// learns them here (spec 0232 D3).
type BuiltinMCPCommand struct {
	// Path is the command's path from the root, segments separated by /.
	Path string
	// Features are every feature the command needs, outermost first. Empty
	// for a command every tool has.
	Features []string
	// Default reports whether the framework puts the command on the surface
	// itself.
	Default bool
	// ReadOnly reports whether the command declares that it changes nothing.
	ReadOnly bool
	// KeptOff reports whether the framework keeps the command off MCP
	// whatever the tool's lists say (spec 0232 D10), so it is never offered.
	KeptOff bool
}

// builtinMCPCommands leaves out pure groups, which are never served, and the
// mcp command's own subtree, which serves the surface rather than sitting on
// it. TestBuiltinMCPCommands_MatchTheRoot pins it to the framework.
var builtinMCPCommands = []BuiltinMCPCommand{
	{Path: "changelog", Features: []string{"changelog"}, Default: true, ReadOnly: true},
	{Path: "config/convert", Features: []string{"config"}},
	{Path: "config/edit", Features: []string{"config"}},
	{Path: "config/get", Features: []string{"config"}, Default: true, ReadOnly: true},
	{Path: "config/list", Features: []string{"config"}, Default: true, ReadOnly: true},
	{Path: "config/migrate-credentials", Features: []string{"config"}},
	{Path: "config/path", Features: []string{"config"}},
	{Path: "config/set", Features: []string{"config"}},
	{Path: "config/trust", Features: []string{"config"}},
	{Path: "config/unset", Features: []string{"config"}},
	{Path: "config/validate", Features: []string{"config"}, Default: true, ReadOnly: true},
	{Path: "docs", Features: []string{"docs"}, ReadOnly: true},
	{Path: "docs/ask", Features: []string{"docs", "ai"}},
	{Path: "doctor", Features: []string{"doctor"}, Default: true, ReadOnly: true},
	{Path: "doctor/report", Features: []string{"doctor"}},
	{Path: "init", Features: []string{"init"}},
	{Path: "init/ai", Features: []string{"init", "ai"}},
	{Path: "init/bitbucket", Features: []string{"init", "bitbucket"}},
	{Path: "init/codeberg", Features: []string{"init", "codeberg"}},
	{Path: "init/gitea", Features: []string{"init", "gitea"}},
	{Path: "init/github", Features: []string{"init", "github"}},
	{Path: "init/gitlab", Features: []string{"init", "gitlab"}},
	{Path: "man", Features: []string{"man"}},
	{Path: "plugin", Features: []string{"plugins"}, KeptOff: true},
	{Path: "plugin/trust", Features: []string{"plugins"}, KeptOff: true},
	{Path: "telemetry/disable", Features: []string{"telemetry"}},
	{Path: "telemetry/enable", Features: []string{"telemetry"}},
	{Path: "telemetry/reset", Features: []string{"telemetry"}},
	{Path: "telemetry/status", Features: []string{"telemetry"}, Default: true, ReadOnly: true},
	{Path: "update", Features: []string{"update"}},
	{Path: "version", Default: true, ReadOnly: true},
}

// unservedCommands are the commands every tool with MCP has that never sit on
// the surface, so the catalogue leaves them out. A list may still name one.
// TestUnservedCommands_MatchTheRoot pins it to the framework.
var unservedCommands = []string{
	"completion", "completion/bash", "completion/fish", "completion/powershell", "completion/zsh",
	"help",
	"mcp", "mcp/start", "mcp/stream", "mcp/tools",
	"mcp/claude", "mcp/claude/disable", "mcp/claude/enable", "mcp/claude/list",
	"mcp/cursor", "mcp/cursor/disable", "mcp/cursor/enable", "mcp/cursor/list",
	"mcp/vscode", "mcp/vscode/disable", "mcp/vscode/enable", "mcp/vscode/list",
}

// BuiltinMCPCommands returns the framework commands a project with these
// features can put on or take off MCP, in path order.
func BuiltinMCPCommands(features []ManifestFeature) []BuiltinMCPCommand {
	var out []BuiltinMCPCommand

	for _, b := range builtinMCPCommands {
		if b.availableIn(features) && !b.KeptOff {
			out = append(out, b)
		}
	}

	return out
}

func (b BuiltinMCPCommand) availableIn(features []ManifestFeature) bool {
	return !slices.ContainsFunc(b.Features, func(f string) bool { return !featureEnabledIn(features, f) })
}

// missingFeature is the first feature the command needs that features leaves off.
func (b BuiltinMCPCommand) missingFeature(features []ManifestFeature) string {
	for _, f := range b.Features {
		if !featureEnabledIn(features, f) {
			return f
		}
	}

	return ""
}

// isKeptOffMCP reports whether path names a command the framework keeps off
// MCP, or one beneath it.
func isKeptOffMCP(path string) bool {
	return slices.ContainsFunc(builtinMCPCommands, func(b BuiltinMCPCommand) bool {
		return b.KeptOff && (path == b.Path || isUnder(path, b.Path))
	})
}

func builtinMCPCommandAt(path string) (BuiltinMCPCommand, bool) {
	i := slices.IndexFunc(builtinMCPCommands, func(b BuiltinMCPCommand) bool { return b.Path == path })
	if i < 0 {
		return BuiltinMCPCommand{}, false
	}

	return builtinMCPCommands[i], true
}

// isUnder reports whether path sits beneath parent, not at it.
func isUnder(path, parent string) bool {
	return strings.HasPrefix(path, parent+"/")
}

// liveMCPPaths splits an MCP list into the paths the built tool has and the
// dormant ones, which name only built-ins whose feature is off. The built tool
// refuses to serve a list path that names no command, so the root renders only
// the live paths. The manifest keeps the dormant ones for when the feature
// comes back (#308).
func liveMCPPaths(m Manifest, paths []string, withheld bool) (live, dormant []string) {
	for _, path := range paths {
		if isDormantMCPPath(m, path, withheld) {
			dormant = append(dormant, path)
		} else {
			live = append(live, path)
		}
	}

	return live, dormant
}

// noteDormantMCPPaths names the MCP list paths the root leaves out because
// their feature is off.
func (g *Generator) noteDormantMCPPaths(m Manifest) {
	_, enable := liveMCPPaths(m, m.Properties.MCP.Enable, false)
	_, withhold := liveMCPPaths(m, m.Properties.MCP.Withhold, true)

	if dormant := slices.Concat(enable, withhold); len(dormant) > 0 {
		g.props.Logger.Info(fmt.Sprintf("Kept in the manifest but left out of the root, because their feature is off: %s. "+
			"They apply again when the feature is turned back on.", strings.Join(dormant, ", ")))
	}
}

func liveMCPEnable(m Manifest) []string {
	live, _ := liveMCPPaths(m, m.Properties.MCP.Enable, false)

	return live
}

func liveMCPWithhold(m Manifest) []string {
	live, _ := liveMCPPaths(m, m.Properties.MCP.Withhold, true)

	return live
}

// isDormantMCPPath keeps a withheld path whose root an attached or adapter
// command could own: gtb cannot see one, and dropping the withhold would serve
// it against the manifest. Keeping it fails closed. An enabled path needs no
// such care, since leaving it out can only take a command off the surface.
func isDormantMCPPath(m Manifest, path string, withheld bool) bool {
	segments := strings.Split(path, "/")

	if walkCommandPath(m.Commands, segments) != nil || !namesOnlyBuiltinsThatAreOff(m, path) {
		return false
	}

	return !withheld || hasRootCommand(m, segments[0]) || !mayBeAttached(m, segments[0])
}

func namesOnlyBuiltinsThatAreOff(m Manifest, path string) bool {
	known := false

	for _, b := range builtinMCPCommands {
		if b.Path != path && !isUnder(b.Path, path) {
			continue
		}

		if b.availableIn(m.Properties.Features) {
			return false
		}

		known = true
	}

	return known
}

// mayBeAttached counts the external-commands adapter and an unnamed attachment
// as able to own any root, since gtb cannot see what they are called.
func mayBeAttached(m Manifest, root string) bool {
	if m.Properties.ExternalCommandsAdapter {
		return true
	}

	if _, held := attachmentDeclaring(&m, root); held {
		return true
	}

	for _, ec := range m.Properties.ExternalCommands {
		if slices.ContainsFunc(ec.Attach, func(a ManifestExternalAttach) bool { return a.Name == "" }) {
			return true
		}
	}

	return false
}

// hasRootCommand reports whether gtb knows the tool has a root command by this
// name: a generated one, or a built-in whose own feature is on.
func hasRootCommand(m Manifest, name string) bool {
	if walkCommandPath(m.Commands, []string{name}) != nil {
		return true
	}

	return slices.ContainsFunc(builtinMCPCommands, func(b BuiltinMCPCommand) bool {
		if b.Path != name && !isUnder(b.Path, name) {
			return false
		}

		return len(b.Features) == 0 || featureEnabledIn(m.Properties.Features, b.Features[0])
	})
}
