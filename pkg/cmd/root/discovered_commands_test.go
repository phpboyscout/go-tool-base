package root

import (
	"strings"
	"testing"

	"github.com/spf13/afero"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/features"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func discoveredRegistry(t *testing.T, feature p.FeatureID, provider setup.DiscoveredCommandsProvider) features.Registry {
	t.Helper()

	reg := features.NewRegistry()
	for _, d := range p.DescriptorsIn(features.Default().Snapshot()) {
		require.NoError(t, reg.Declare(d))
	}

	require.NoError(t, reg.Declare(p.FeatureDescriptor{ID: feature, ConstName: "Probe", ConstPackage: "example.com/probe", Kind: p.KindLink}))
	setup.RegisterDiscoveredCommandsOn(reg, feature, provider)

	return reg
}

func runnable(use string) *setup.Command {
	return setup.Wrap("", &cobra.Command{Use: use, RunE: func(*cobra.Command, []string) error { return nil }})
}

// TestDiscoveredCommands_AnExistingNameWins: a command found at run time, such
// as a plugin, loses to every command already on the root, the tool's own
// included. The skip is logged and noted on the root for doctor (spec 0223
// D26).
func TestDiscoveredCommands_AnExistingNameWins(t *testing.T) {
	t.Parallel()

	const feature = p.FeatureID("discovery-probe")

	reg := discoveredRegistry(t, feature, func(*p.Props) []*setup.Command {
		return []*setup.Command{runnable("heavy"), runnable("deploy"), runnable("version"), runnable("dep"), nil}
	})

	log := logger.NewBuffer()
	props := &p.Props{
		Tool:   p.Tool{Name: "owned", Features: p.SetFeatures(p.Enable(feature))},
		Logger: log,
		FS:     afero.NewMemMapFs(),
		Assets: p.NewAssets(),
	}
	deployCmd := runnable("deploy")
	deployCmd.Aliases = []string{"dep"}
	root := NewCmdRootWithOptions(props, WithRegistry(reg), WithSubcommands(deployCmd))

	heavy, _, err := root.Find([]string{"heavy"})
	require.NoError(t, err)
	assert.Equal(t, feature, setup.FeatureOf(heavy))

	deploy, _, err := root.Find([]string{"deploy"})
	require.NoError(t, err)
	assert.Empty(t, setup.FeatureOf(deploy), "the tool's own command keeps its name")

	assert.True(t, log.ContainsLevel(logger.WarnLevel, "deploy"))

	skipped := strings.Join(setup.SkippedCommands(root.Command), "\n")
	assert.Len(t, setup.SkippedCommands(root.Command), 3)
	assert.Contains(t, skipped, `"deploy"`)
	assert.Contains(t, skipped, `"version"`)
	assert.Contains(t, skipped, `"dep"`, "an alias is a taken name")
}

// TestDiscoveredCommands_CobrasOwnNamesAreTaken: cobra adds these commands only
// when the tree runs, and only if the name is free, so nothing is on the root
// yet to lose to (#318).
func TestDiscoveredCommands_CobrasOwnNamesAreTaken(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"help", "completion", "__complete", "__completeNoDesc"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			const feature = p.FeatureID("discovery-cobra")

			reg := discoveredRegistry(t, feature, func(*p.Props) []*setup.Command { return []*setup.Command{runnable(name)} })
			props := &p.Props{
				Tool:   p.Tool{Name: "owned", Features: p.SetFeatures(p.Enable(feature))},
				Logger: logger.NewNoop(),
				FS:     afero.NewMemMapFs(),
				Assets: p.NewAssets(),
			}
			root := NewCmdRootWithOptions(props, WithRegistry(reg))

			assert.Empty(t, commandNamed(root, name))
			require.Len(t, setup.SkippedCommands(root.Command), 1)
			assert.Contains(t, setup.SkippedCommands(root.Command)[0], `"`+name+`"`)
		})
	}
}

// TestDiscoveredCommands_NothingSkippedNotesNothing: a root with no clash has
// nothing for doctor to report.
func TestDiscoveredCommands_NothingSkippedNotesNothing(t *testing.T) {
	t.Parallel()

	const feature = p.FeatureID("discovery-quiet")

	reg := discoveredRegistry(t, feature, func(*p.Props) []*setup.Command { return []*setup.Command{runnable("heavy")} })
	props := &p.Props{
		Tool:   p.Tool{Name: "owned", Features: p.SetFeatures(p.Enable(feature))},
		Logger: logger.NewNoop(),
		FS:     afero.NewMemMapFs(),
		Assets: p.NewAssets(),
	}
	root := NewCmdRootWithOptions(props, WithRegistry(reg))

	assert.Empty(t, setup.SkippedCommands(root.Command))
}
