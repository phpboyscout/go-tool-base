// Package enable is the gtb-only `enable` command. It turns on a capability of
// a generated tool and rewrites the existing generated wiring to match, as
// opposed to `generate`, which adds new user-facing surface (commands, flags,
// config fields).
//
// Simple on/off built-in features (ai, config, telemetry, init, update, mcp,
// docs, doctor, changelog) are a positional argument on `enable` itself —
// `gtb enable ai` flips properties.features in .gtb/manifest.yaml and re-renders
// the root command. Capabilities with their own configuration are scoped
// subcommands: `gtb enable signing` turns on consumer-side release-signing
// verification with its own flag set. cobra routes a first argument that
// matches a subcommand (signing) there, and otherwise falls through to the
// parent's positional feature handler.
//
// This package lives under internal/cmd/ because the commands belong to the
// framework author, not the framework's downstream consumers. See
// https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0086-enable-disable-features and
// https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0071-signing-generator-feature.
package enable

import (
	"strings"

	"github.com/spf13/cobra"

	icmd "gitlab.com/phpboyscout/go-tool-base/cli/pkg/cmd"
	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// NewCmdEnable returns the top-level `gtb enable [feature]` command. A built-in
// feature passed positionally is toggled on; a first argument matching a scoped
// subcommand (signing) routes there instead; no argument opens the feature
// picker.
func NewCmdEnable(p *props.Props) *setup.Command {
	var opts icmd.FeatureToggleOptions

	cmd := &cobra.Command{
		Use:   "enable [feature...]",
		Short: "Enable a capability on a generated project",
		Long: `Turn on a capability of a generated project, re-rendering the generated
wiring to match.

Pass one or more built-in features as positional arguments to toggle them on:
  ` + strings.Join(generator.ToggleableFeatures, ", ") + `
This flips properties.features in .gtb/manifest.yaml and re-renders the root
command's props.SetFeatures(...). Because the change lives in the manifest it
survives 'gtb regenerate project'. With no feature, an interactive multi-select
of the currently-disabled features is shown (a name is required in CI).

Capabilities with their own configuration are scoped subcommands:
  signing   Turn on consumer-side release-signing verification: scaffold
            internal/trustkeys, wire props.Signing, and emit the enforcement
            defaults (run 'gtb enable signing --help').
  mcp       With no argument, turn on the mcp feature. With one or more command
            paths, put those commands back on the MCP tool surface (run
            'gtb enable mcp --help').
  plugins   Make the project a plugin host (preview) and embed its plugin keys
            and partners (run 'gtb enable plugins --help').`,
		Example: `  gtb enable ai                       # turn on the AI feature
  gtb enable ai config telemetry      # turn on several at once
  gtb enable                          # pick features interactively
  gtb enable signing --email release@example.com
  gtb enable mcp post                 # expose the 'post' command as an MCP tool`,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return icmd.RunFeatureToggle(cmd, p, opts, args, true)
		},
	}

	cmd.Flags().StringVarP(&opts.Path, "path", "p", ".", "Path to project root")
	icmd.AddOverwriteFlag(cmd, &opts.Overwrite)

	enableCmd := setup.Wrap("", cmd)
	enableCmd.Register(
		NewCmdEnableSigning(p),
		NewCmdEnableMCP(p),
		NewCmdEnablePlugins(p),
	)

	return enableCmd
}
