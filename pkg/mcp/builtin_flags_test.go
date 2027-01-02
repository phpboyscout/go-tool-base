package mcp_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/features"
	mcpcobra "gitlab.com/phpboyscout/go/mcp/cobra"

	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/changelog"
	configcmd "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/docs"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/doctor"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/initialise"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/man"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/cmd/update"
	versioncmd "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/version"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/mcp"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	_ "gitlab.com/phpboyscout/go-tool-base/pkg/setup/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// builtinFlags is every flag an agent may set on a built-in command, once an
// author puts the command on MCP. A flag added to a built-in fails the test
// until it is listed here, or withheld because it reveals a secret, overwrites
// or deletes without asking, or reaches outside the tool's own state (#298).
var builtinFlags = map[string][]string{
	"changelog": {"latest", "since", "version"},
	// Both files are the command's whole purpose and it requires them. It reads
	// only a config file it can parse, and never writes over a file.
	"config convert":             {"from", "to"},
	"config edit":                {"editor"}, // needs a terminal, which an MCP call never has
	"config get":                 {},
	"config list":                {},
	"config migrate-credentials": {"dry-run", "env-var", "keychain-service", "target"},
	"config path":                {"writable"},
	"config set":                 {},
	"config trust":               {"forget", "list"},
	"config unset":               {},
	"config validate":            {},
	"docs":                       {"provider"},
	"docs ask":                   {"no-style", "provider"},
	"docs serve":                 {"open", "port", "provider"},
	"doctor":                     {"fail-on"},
	"doctor report":              {},
	"init": {
		"skip-ai", "skip-bitbucket", "skip-codeberg", "skip-gitea", "skip-gitlab", "skip-key", "skip-login", "skip-telemetry",
	},
	"init ai":           {},
	"init bitbucket":    {},
	"init codeberg":     {},
	"init config team":  {},
	"init gitea":        {},
	"init github":       {},
	"init gitlab":       {},
	"man":               {},
	"telemetry disable": {},
	"telemetry enable":  {},
	"telemetry reset":   {},
	"telemetry status":  {},
	"update":            {"pin", "rollback", "unpin", "version"},
	"version":           {"check"},
}

func TestBindingOptions_BuiltinFlagsAnAgentMaySet(t *testing.T) {
	t.Parallel()

	p := &props.Props{
		Tool: props.Tool{
			Name:     "tool",
			Features: props.SetFeatures(everyFeature()...),
			Config:   props.ConfigSpec{Sources: []props.ConfigSource{{Name: "team", Kind: "file"}}},
		},
		Logger: logger.NewNoop(), Version: version.Info{Version: "1.2.3"},
		// docs serve is there only when the static site is embedded.
		Assets: props.NewAssets(props.AssetMap{"site": fstest.MapFS{"assets/site/index.html": {}}}),
	}

	root := &cobra.Command{Use: "tool"}
	root.SetOut(io.Discard)

	for _, cmd := range []*setup.Command{
		changelog.NewCmdChangelog(p), configcmd.NewCmdConfig(p), docs.NewCmdDocs(p), doctor.NewCmdDoctor(p), initialise.NewCmdInit(p),
		man.NewCmdMan(p), telemetry.NewCmdTelemetry(p), update.NewCmdUpdate(p), versioncmd.NewCmdVersion(p),
	} {
		root.AddCommand(cmd.Command)
	}

	p.Tool.MCP.Enable = runnable(root)

	binding, err := mcpcobra.Bind(root, append(mcp.BindingOptions(p), mcpcobra.WithExecutable(os.Args[0]))...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = binding.Shutdown(context.Background()) })

	got := map[string][]string{}

	for _, operation := range binding.Operations() {
		var tool exported
		require.NoError(t, json.Unmarshal(operation.Definition.InputSchema, &tool.Schema))

		flags := make([]string, 0)
		for flag := range tool.Schema.Properties.Flags.Properties {
			flags = append(flags, flag)
		}

		slices.Sort(flags)

		got[strings.ReplaceAll(strings.TrimPrefix(operation.Definition.Name, "tool_"), "_", " ")] = flags
	}

	assert.Equal(t, builtinFlags, got)
}

// everyFeature turns on all that is linked here: a feature adds its own flags
// and commands to init.
func everyFeature() []props.FeatureState {
	var states []props.FeatureState
	for _, d := range props.DescriptorsIn(features.Default().Snapshot()) {
		states = append(states, props.Enable(d.FeatureID()))
	}

	return states
}

// runnable returns the path of every command beneath cmd that does something.
func runnable(cmd *cobra.Command) []string {
	var paths []string

	for _, child := range cmd.Commands() {
		if child.Runnable() && !setup.IsGroup(child) {
			paths = append(paths, strings.ReplaceAll(strings.TrimPrefix(child.CommandPath(), "tool "), " ", "/"))
		}

		paths = append(paths, runnable(child)...)
	}

	return paths
}
