package generator

import (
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
	{Path: "plugin", Features: []string{"plugins"}},
	{Path: "plugin/trust", Features: []string{"plugins"}},
	{Path: "telemetry/disable", Features: []string{"telemetry"}},
	{Path: "telemetry/enable", Features: []string{"telemetry"}},
	{Path: "telemetry/reset", Features: []string{"telemetry"}},
	{Path: "telemetry/status", Features: []string{"telemetry"}, Default: true, ReadOnly: true},
	{Path: "update", Features: []string{"update"}},
	{Path: "version", Default: true, ReadOnly: true},
}

// BuiltinMCPCommands returns the framework commands a project with these
// features has, in path order.
func BuiltinMCPCommands(features []ManifestFeature) []BuiltinMCPCommand {
	var out []BuiltinMCPCommand

	for _, b := range builtinMCPCommands {
		if b.availableIn(features) {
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
