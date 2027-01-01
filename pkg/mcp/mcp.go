// Package mcp is GTB's glue over the go/mcp module, and the link that gives a
// tool the mcp feature. A blank import from the tool's main (the generator
// writes cmd/<name>/mcp.go to do so) declares the feature as a link kind and
// contributes the `mcp` command to the root, with the framework's conventions
// applied once (spec 0201 D1, spec 0202 D1). Nothing else in the framework
// imports go/mcp, so a binary without the import carries neither the module
// nor the MCP SDK.
package mcp

import (
	"log/slog"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gitlab.com/phpboyscout/go/mcp/cli"
	mcpcobra "gitlab.com/phpboyscout/go/mcp/cobra"
	"gitlab.com/phpboyscout/go/mcp/server"

	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// Feature is the feature this import declares: props.McpCmd, kept there as
// the ID so a main that names it links nothing.
const Feature = feature.ID

// PackagePath is this package's import path, the ConstPackage the descriptor
// carries: for a link, the package to blank-import.
const PackagePath = feature.PackagePath

func init() {
	props.RegisterFeature(feature.Descriptor)

	setup.RegisterRootCommands(Feature, func(p *props.Props) *setup.Command {
		return NewCmdMCP(p, p.GetLogLevel())
	})
}

// withheldFlags are never published. The root's persistent flags steer the
// process, not the command: --config would let a client point the tool at
// another configuration file, and the rest describe the terminal it is not
// sitting at. --unmask shows a stored credential in clear, which an agent
// never gets, in any command of any tool (#297). --output stays, because a
// client wants JSON.
var withheldFlags = map[string]bool{"config": true, "debug": true, "ci": true, "accessible": true, "unmask": true}

// NewCmdMCP builds the `mcp` command for a tool: exposure from the command
// tree's own enables and the author's enable list, less the withhold list, the framework's global
// flags withheld, operations grouped by feature, the publication mode from
// props.Tool.MCP, the tool's identity, and logs on the invocation's error
// stream at the level the root's --debug also moves (stdout carries the
// protocol). extra options come last, so a host or a test can add or override.
func NewCmdMCP(p *props.Props, level *slog.LevelVar, extra ...cli.Option) *setup.Command {
	options := make([]cli.Option, 0, 5+len(extra)) //nolint:mnd // the five conventions below
	options = append(options,
		cli.WithLogLevel(level),
		cli.WithLogger(slog.New(slog.NewTextHandler(p.GetIO().Err(), &slog.HandlerOptions{Level: level}))),
		cli.WithBinding(BindingOptions(p)...),
		cli.WithServer(ServerOptions(p)...),
		cli.WithServerName(p.Tool.Name),
	)

	cmd := cli.Command(append(options, extra...)...)

	// An MCP server's stdout carries JSON-RPC frames: neither the pre-run
	// update check's output nor a consent prompt may race it. Both stamps
	// cover the whole subtree.
	setup.MarkSkipUpdateCheck(cmd)
	setup.MarkProtocolStdout(cmd)

	// The exposure policy cannot fail and the tree is whole only once a
	// command runs, so the list is checked where serving starts (spec 0213 D7).
	for _, sub := range cmd.Commands() {
		if servingCommands[sub.Name()] {
			guardServing(p, sub)
		}
	}

	return setup.Wrap(props.McpCmd, cmd)
}

// BindingOptions are GTB's conventions for the Cobra binding: a command is
// exposed when it carries its own enable or is on the tool's enable list, and
// its author did not exclude it, and neither it nor an ancestor is on the
// withhold list (spec 0232 D1) or kept off MCP (D10); the global flags and the
// marked ones (spec 0228 D3) withheld; and the wrapper's feature as the search
// group.
func BindingOptions(p *props.Props) []mcpcobra.BindingOption {
	return []mcpcobra.BindingOption{
		mcpcobra.WithExposure(exposing(p)),
		mcpcobra.WithFlagFilter(func(_ *cobra.Command, flag *pflag.Flag) bool {
			return !withheldFlags[flag.Name] && !setup.IsFlagWithheldFromMCP(flag)
		}),
		mcpcobra.WithGroup(featureGroup),
	}
}

// exposing reports whether a command is on the tool's surface.
func exposing(p *props.Props) func(*cobra.Command) bool {
	withheld := withholding(p.Tool.MCP.Withhold)
	listed := enabling(p.Tool.MCP.Enable)

	return func(cmd *cobra.Command) bool {
		return (setup.IsExposedToMCP(cmd) || (listed(cmd) && !excluded(cmd))) && !setup.IsGroup(cmd) && !withheld(cmd) && !setup.IsKeptOffMCP(cmd)
	}
}

// ServerOptions are the protocol server's identity and publication mode.
func ServerOptions(p *props.Props) []server.Option {
	options := []server.Option{server.WithIdentity(p.Tool.Name, p.Version.GetVersion())}
	if p.Tool.MCP.Direct() {
		options = append(options, server.WithMode(server.Direct))
	}

	return options
}

// featureGroup names the operation's group after the feature its command was
// wrapped with, falling back to the parent command's name for a bare tree.
func featureGroup(cmd *cobra.Command) string {
	if feature := setup.FeatureOf(cmd); feature != "" {
		return string(feature)
	}

	if parent := cmd.Parent(); parent != nil && parent.HasParent() {
		return parent.Name()
	}

	return ""
}
