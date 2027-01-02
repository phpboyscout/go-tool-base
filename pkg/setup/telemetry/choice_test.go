package telemetry

import (
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	configafero "gitlab.com/phpboyscout/go/config-afero"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const (
	on  = "telemetry:\n  enabled: true\n"
	off = "telemetry:\n  enabled: false\n"

	ownFile     = "/home/user/.test-tool/config.yaml"
	systemFile  = "/etc/test-tool/config.yaml"
	projectFile = "/work/repo/.test-tool.yaml"
)

// choiceProps layers the files lowest first, writing those with content.
func choiceProps(t *testing.T, order []string, content map[string]string, extra ...config.StoreOption) *props.Props {
	t.Helper()

	fs := afero.NewMemMapFs()
	for path, text := range content {
		require.NoError(t, afero.WriteFile(fs, path, []byte(text), 0o600))
	}

	opts := append([]config.StoreOption{config.WithFiles(configafero.Wrap(fs), order...)}, extra...)

	store, err := config.NewStore(t.Context(), opts...)
	require.NoError(t, err)

	return &props.Props{Tool: props.Tool{Name: "test-tool"}, Logger: logger.NewNoop(), FS: fs, Config: store}
}

func savedIn(t *testing.T, p *props.Props, path string) string {
	t.Helper()

	content, err := afero.ReadFile(p.FS, path)
	require.NoError(t, err)

	return string(content)
}

func TestSaveChoice_DisableAlsoTurnsATrustedProjectFileOff(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{ownFile: on, projectFile: on})
	require.NoError(t, setup.TrustProjectConfig(p.FS, p.Tool, projectFile))

	saved, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)

	assert.Equal(t, SavedChoice{ProjectFile: projectFile, TrustWithdrawn: true}, saved)
	assert.Equal(t, off, savedIn(t, p, ownFile))
	assert.Equal(t, off, savedIn(t, p, projectFile))
}

func TestSaveChoice_LeavesAProjectFileThatDoesNotTurnTelemetryOn(t *testing.T) {
	t.Parallel()

	for name, project := range map[string]string{"silent": "log:\n  level: debug\n", "off": off} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{ownFile: on, projectFile: project})

			saved, err := SaveChoice(t.Context(), p, false)
			require.NoError(t, err)

			assert.Equal(t, SavedChoice{}, saved)
			assert.Equal(t, off, savedIn(t, p, ownFile))
			assert.Equal(t, project, savedIn(t, p, projectFile))
		})
	}
}

func TestSaveChoice_EnableNeverChangesAProjectFile(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{projectFile: off})

	saved, err := SaveChoice(t.Context(), p, true)
	require.NoError(t, err)

	assert.Equal(t, SavedChoice{OverriddenBy: projectFile}, saved)
	assert.Equal(t, on, savedIn(t, p, ownFile))
	assert.Equal(t, off, savedIn(t, p, projectFile))
}

func TestSaveChoice_WritesTheUsersFileOverTheSystemOne(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{systemFile, ownFile}, map[string]string{systemFile: on})

	_, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)

	assert.Equal(t, off, savedIn(t, p, ownFile))
	assert.Equal(t, on, savedIn(t, p, systemFile))
}

func TestSaveChoice_NamesTheVariableThatOverridesIt(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{ownFile}, nil,
		config.WithEnv("TEST_TOOL", config.WithEnviron(func() []string { return []string{"TEST_TOOL_TELEMETRY_ENABLED=true"} })))

	saved, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)

	assert.Equal(t, SavedChoice{OverriddenBy: "TEST_TOOL_TELEMETRY_ENABLED"}, saved)
}

// A project-named file the user passes with --config is the only place to save.
func TestSaveChoice_WritesAProjectNamedFileWhenItIsTheOnlyOne(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{projectFile}, map[string]string{projectFile: on})

	saved, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)

	assert.Equal(t, SavedChoice{}, saved)
	assert.Equal(t, off, savedIn(t, p, projectFile))
}

// TELEMETRY_ENABLED is read by name, so the store never sees it.
func TestSaveChoice_NamesTheVariableReadOutsideTheStore(t *testing.T) {
	for name, tt := range map[string]struct {
		value, own string
		enable     bool
		want       SavedChoice
	}{
		"on beats disable":  {value: "true", own: on, want: SavedChoice{OverriddenBy: setup.EnvTelemetryEnabled}},
		"off beats enable":  {value: "false", own: off, enable: true, want: SavedChoice{OverriddenBy: setup.EnvTelemetryEnabled}},
		"off and disable":   {value: "false", own: on},
		"on and enable":     {value: "true", own: off, enable: true},
		"unreadable is off": {value: "maybe", own: off, enable: true, want: SavedChoice{OverriddenBy: setup.EnvTelemetryEnabled}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(setup.EnvTelemetryEnabled, tt.value)

			p := choiceProps(t, []string{ownFile}, map[string]string{ownFile: tt.own})

			saved, err := SaveChoice(t.Context(), p, tt.enable)
			require.NoError(t, err)
			assert.Equal(t, tt.want, saved)
		})
	}
}

func TestSaveChoice_TheVariableDecidesOverAProjectFile(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "true")

	p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{projectFile: off})

	saved, err := SaveChoice(t.Context(), p, true)
	require.NoError(t, err)
	assert.Equal(t, SavedChoice{}, saved)
}

func TestSaveChoice_IgnoresTheVariableWhenTheKeyIsFileOnly(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "true")

	p := choiceProps(t, []string{ownFile}, map[string]string{ownFile: on})
	p.Tool.Config.FileOnly = []string{setup.ConfigKeyTelemetryEnabled}

	saved, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)
	assert.Equal(t, SavedChoice{}, saved)
}

func TestSaveChoice_AFileThatWasNeverTrustedLosesNoTrust(t *testing.T) {
	t.Parallel()

	p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{ownFile: on, projectFile: on})

	saved, err := SaveChoice(t.Context(), p, false)
	require.NoError(t, err)
	assert.Equal(t, SavedChoice{ProjectFile: projectFile}, saved)
}

func TestSaveChoice_AnAuthorWhoForcesTelemetryOnDecidesOverEverything(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "false")

	for name, tt := range map[string]struct {
		enable bool
		want   string
	}{
		"enable holds":         {enable: true},
		"disable names author": {want: setup.TelemetryDecidedByAuthor},
	} {
		t.Run(name, func(t *testing.T) {
			p := choiceProps(t, []string{ownFile, projectFile}, map[string]string{projectFile: off})
			p.Tool.Telemetry.ForceEnabled = true

			saved, err := SaveChoice(t.Context(), p, tt.enable)
			require.NoError(t, err)
			assert.Equal(t, SavedChoice{OverriddenBy: tt.want}, saved)
			assert.True(t, setup.ResolveTelemetry(p).Enabled)
		})
	}
}
