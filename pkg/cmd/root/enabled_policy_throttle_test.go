package root

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	forgetest "gitlab.com/phpboyscout/go/forge/test"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// #244: under the enabled policy a declined update blocks every command run at
// a terminal until the tool is updated, not only the run that made the check.

func throttledProps(t *testing.T, policy p.UpdatePolicy, running string) *p.Props {
	t.Helper()

	props := newUpdateProps(t, running, forgetest.New(forgetest.WithRelease("v2.0.0")))
	props.Tool.UpdatePolicy = policy
	props.IO = promptIO("n")
	props.Tool.UpdateCheckInterval = 24 * time.Hour

	return props
}

func TestCheckForUpdates_EnabledPolicyBlocksEveryDeclinedRun(t *testing.T) {
	t.Setenv("CI", "")

	props := throttledProps(t, p.UpdatePolicyEnabled, "v1.0.0")

	for run := 1; run <= 3; run++ {
		props.IO = promptIO("n")

		result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

		require.Error(t, result.Error, "run %d is refused", run)
		assert.Contains(t, result.Error.Error(), "is required before continuing")
	}
}

func TestCheckForUpdates_ThrottledRunWithinTheInterval(t *testing.T) {
	t.Setenv("CI", "")

	tests := []struct {
		name    string
		policy  p.UpdatePolicy
		running string
		cached  string
		blocked bool
	}{
		{name: "enabled and behind the cached version", policy: p.UpdatePolicyEnabled, running: "v1.0.0", cached: "v2.0.0", blocked: true},
		{name: "enabled and updated since", policy: p.UpdatePolicyEnabled, running: "v2.0.0", cached: "v2.0.0"},
		{name: "enabled with nothing cached", policy: p.UpdatePolicyEnabled, running: "v1.0.0"},
		{name: "prompt keeps running", policy: p.UpdatePolicyPrompt, running: "v1.0.0", cached: "v2.0.0"},
		{name: "disabled keeps running", policy: p.UpdatePolicyDisabled, running: "v1.0.0", cached: "v2.0.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			props := throttledProps(t, tt.policy, tt.running)
			require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, tt.cached))

			result := checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

			assert.Equal(t, tt.blocked, result.Error != nil, "error: %v", result.Error)
			assert.False(t, loggedAt(t, props, logger.WarnLevel, "Continuing with an out of date version"),
				"prompt asks only when a check runs")
			assert.False(t, loggedAt(t, props, logger.WarnLevel, "upgrade when ready"),
				"disabled says so only when a check runs")
		})
	}
}

func TestCheckForUpdates_ThrottledEnabledPolicyLeavesTheseAlone(t *testing.T) {
	t.Run("a run with no terminal", func(t *testing.T) {
		t.Setenv("CI", "")

		props := throttledProps(t, p.UpdatePolicyEnabled, "v1.0.0")
		props.IO = nonInteractiveIO()
		require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))

		require.NoError(t, checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState()).Error)
	})

	t.Run("CI", func(t *testing.T) {
		t.Setenv("CI", "true")

		props := throttledProps(t, p.UpdatePolicyEnabled, "v1.0.0")
		require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))

		require.NoError(t, checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState()).Error)
	})

	t.Run("an exempt command", func(t *testing.T) {
		t.Setenv("CI", "")

		props := throttledProps(t, p.UpdatePolicyEnabled, "v1.0.0")
		require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))

		cmd := setup.MarkSkipUpdateCheck(mkUpdateCmd(t))

		require.NoError(t, checkForUpdates(context.Background(), cmd, props, newRootState()).Error)
	})

	t.Run("an install a package manager owns", func(t *testing.T) {
		t.Setenv("CI", "")

		props := throttledProps(t, p.UpdatePolicyEnabled, "v1.0.0")
		require.NoError(t, setup.SetCheckedVersion(props.FS, props.Tool, "v2.0.0"))

		state := newRootState()
		owned := true
		state.packaged = &owned

		require.NoError(t, checkForUpdates(context.Background(), mkUpdateCmd(t), props, state).Error)
	})
}
