package root

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// Spec 0221 D1.
func TestPromptTelemetryConsent_CreatesTheToolsDirectory(t *testing.T) {
	testutil.EachConfigDir(t, testPromptTelemetryConsent_CreatesTheToolsDirectory)
}

func testPromptTelemetryConsent_CreatesTheToolsDirectory(t *testing.T, style p.ConfigDir) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "")

	props := consentProps(t, "", true)
	props.Tool.Config.Dir = style
	props.IO = promptIO("n")

	promptTelemetryConsent(t.Context(), props)

	exists, err := afero.DirExists(props.FS, setup.ConfigDir(props.Tool))
	require.NoError(t, err)
	assert.True(t, exists)
}

// The answer goes to the user's own file, so an untrusted project file, whose
// telemetry keys are ignored, can't make the question come back.
func TestPromptTelemetryConsent_AnswerHoldsBesideAProjectFile(t *testing.T) {
	for name, trusted := range map[string]bool{"untrusted": false, "trusted": true} {
		t.Run(name, func(t *testing.T) { testPromptTelemetryConsent_AnswerHoldsBesideAProjectFile(t, trusted) })
	}
}

func testPromptTelemetryConsent_AnswerHoldsBesideAProjectFile(t *testing.T, trusted bool) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "")

	const project = "log:\n  level: debug\n"

	projectPath := filepath.Join(t.TempDir(), ".covconsenttool.yaml")
	require.NoError(t, os.WriteFile(projectPath, []byte(project), 0o600))

	props := consentProps(t, "", true)
	props.FS = afero.NewOsFs()
	props.IO = promptIO("y")
	own := filepath.Join(setup.ConfigDir(props.Tool), "config.yaml")

	load := func() {
		store, err := buildConfigStore(t.Context(), ConfigLoadOptions{
			Props: props, AllowEmpty: true, CfgPaths: []string{own}, ProjectConfigPath: projectPath,
		})
		require.NoError(t, err)

		props.Config = store
	}

	if trusted {
		require.NoError(t, setup.TrustProjectConfig(props.FS, props.Tool, projectPath))
	}

	load()
	promptTelemetryConsent(t.Context(), props)
	load()

	assert.True(t, props.Config.View().GetBool(setup.ConfigKeyTelemetryEnabled))
	assert.True(t, consentPromptDeferred(props, props.Config.View()), "the question is not asked again")

	content, err := os.ReadFile(projectPath)
	require.NoError(t, err)
	assert.Equal(t, project, string(content))
}

// Spec 0221 D1.
func TestCheckForUpdates_ReadsTheLastCheckFromTheToolsDirectory(t *testing.T) {
	testutil.EachConfigDir(t, testCheckForUpdates_ReadsTheLastCheckFromTheToolsDirectory)
}

func testCheckForUpdates_ReadsTheLastCheckFromTheToolsDirectory(t *testing.T, style p.ConfigDir) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "")

	props := outdatedProps(t, p.UpdatePolicyPrompt, promptIO("n"))
	props.Tool.Config.Dir = style
	require.NoError(t, setup.SetTimeSinceLast(props.FS, props.Tool, setup.CheckedKey))

	stale := time.Now().Add(-30 * 24 * time.Hour)
	require.NoError(t, props.FS.Chtimes(filepath.Join(setup.ConfigDir(props.Tool), "last_checked"), stale, stale))

	checkForUpdates(context.Background(), mkUpdateCmd(t), props, newRootState())

	assert.True(t, loggedAt(t, props, logger.DebugLevel, "time since last update check"))
}
