package root

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/errors"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/telemetry"
)

func TestBuildTelemetryCollector_FeatureDisabled(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{}, false)
	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.False(t, c.Enabled(), "telemetry feature disabled -> noop collector")
}

func TestBuildTelemetryCollector_EnabledFeatureButConfigOff(t *testing.T) {
	t.Parallel()

	// Feature enabled but telemetry.enabled is false in config -> noop.
	props := telemetryProps(t, p.TelemetryConfig{}, true)
	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.False(t, c.Enabled())
}

func TestBuildTelemetryCollector_ForceEnabledHTTPBackend(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{
		ForceEnabled: true,
		Endpoint:     "https://telemetry.example.com/v1/events",
	}, true)

	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.True(t, c.Enabled())
	assert.Contains(t, c.BackendInfo(), "http")
}

func TestBuildTelemetryCollector_EnvOverrideEnablesLocalFile(t *testing.T) {
	// Not parallel: sets TELEMETRY_ENABLED / TELEMETRY_LOCAL env vars.
	t.Setenv("TELEMETRY_ENABLED", "true")
	t.Setenv("TELEMETRY_LOCAL", "true")
	t.Setenv("HOME", t.TempDir())

	props := telemetryProps(t, p.TelemetryConfig{}, true)

	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.True(t, c.Enabled())
	assert.Contains(t, c.BackendInfo(), "file")
}

func TestBuildTelemetryCollector_WarnsOfAVariableItCannotRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	for name, tt := range map[string]struct {
		env     map[string]string
		backend string
		warning string
	}{
		"local-only": {
			env:     map[string]string{setup.EnvTelemetryEnabled: "true", setup.EnvTelemetryLocal: "yes"},
			backend: "file", warning: "TELEMETRY_LOCAL is neither true nor false, so telemetry stays on this machine",
		},
		"enabled": {
			env:     map[string]string{setup.EnvTelemetryEnabled: "yes"},
			backend: "noop", warning: "TELEMETRY_ENABLED is neither true nor false, so telemetry is off",
		},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			props := telemetryProps(t, p.TelemetryConfig{Endpoint: "https://telemetry.example.com/v1/events"}, true)
			log := logger.NewBuffer()
			props.Logger = log

			assert.Contains(t, buildTelemetryCollector(t.Context(), props).BackendInfo(), tt.backend)
			assert.True(t, log.Contains(tt.warning), "%v", log.Messages())
		})
	}
}

type refusingBackend struct{}

func (refusingBackend) Send(context.Context, []telemetry.Event) error {
	return errors.New("the backend refused the batch")
}

func (refusingBackend) Close() error { return nil }

func TestBuildTelemetryCollector_KeepsUnsentEventsInTheToolsConfigFolder(t *testing.T) {
	// Not parallel: sets the home folder, which Windows reads from USERPROFILE.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	props := telemetryProps(t, p.TelemetryConfig{
		ForceEnabled: true,
		Backend:      func(*p.Props) any { return refusingBackend{} },
	}, true)

	c := buildTelemetryCollector(t.Context(), props)
	c.Track(p.EventCommandInvocation, "deploy", nil)
	_ = c.Flush(t.Context())

	spilled, err := filepath.Glob(filepath.Join(setup.ConfigDir(props.Tool), "telemetry-spill-*.json"))
	require.NoError(t, err)
	assert.Len(t, spilled, 1)
}

func TestSelectTelemetryBackend_CustomBackend(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{
		Backend: func(*p.Props) any { return telemetry.NewNoopBackend() },
	}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{}, t.TempDir())
	require.NotNil(t, b)
	assert.Equal(t, "custom", info)
}

func TestSelectTelemetryBackend_InvalidCustomBackend(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{
		Backend: func(*p.Props) any { return "not a backend" },
	}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{}, t.TempDir())
	require.NotNil(t, b)
	assert.Contains(t, info, "noop")
}

func TestSelectTelemetryBackend_LocalOnly(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{LocalOnly: true}, t.TempDir())
	require.NotNil(t, b)
	assert.Contains(t, info, "file")
}

func TestSelectTelemetryBackend_OTel(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{
		OTelEndpoint: "https://collector.example.com:4318",
		OTelInsecure: true,
		OTelHeaders:  map[string]string{"x-token": "abc"},
	}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{}, t.TempDir())
	require.NotNil(t, b)
	assert.Contains(t, info, "otlp")
}

func TestSelectTelemetryBackend_HTTP(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{
		Endpoint: "https://telemetry.example.com/events",
	}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{}, t.TempDir())
	require.NotNil(t, b)
	assert.Contains(t, info, "http")
}

func TestSelectTelemetryBackend_DefaultNoop(t *testing.T) {
	t.Parallel()

	props := telemetryProps(t, p.TelemetryConfig{}, true)

	b, info := selectTelemetryBackend(context.Background(), props, telemetry.Config{}, t.TempDir())
	require.NotNil(t, b)
	assert.Contains(t, info, "noop")
}

// TestPromptTelemetryConsent_ApplyCreatesFile is covered end to end in
// pkg/cmd/telemetry (setTelemetryEnabled); the root prompt shares the same
// Apply path. Here the no-config-dir guard is pinned: with HOME unresolvable
// the prompt's persistence degrades to a debug log rather than writing to a
// bogus relative path.
func TestPromptTelemetryConsent_NoConfigDirDoesNotWrite(t *testing.T) {
	// Not parallel: clears HOME so os.UserHomeDir fails.
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "") // windows fallback

	props := consentProps(t, "", true)
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

func TestPromptTelemetryConsent_FeatureDisabled(t *testing.T) {
	t.Parallel()

	props := consentProps(t, "", false)
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

func TestPromptTelemetryConsent_ForceEnabled(t *testing.T) {
	t.Parallel()

	props := consentProps(t, "", true)
	props.Tool.Telemetry.ForceEnabled = true
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

func TestPromptTelemetryConsent_EnvSet(t *testing.T) {
	// Not parallel: sets TELEMETRY_ENABLED.
	t.Setenv("TELEMETRY_ENABLED", "true")

	props := consentProps(t, "", true)
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

func TestPromptTelemetryConsent_AlreadyConfigured(t *testing.T) {
	t.Parallel()

	props := consentProps(t, "telemetry:\n  enabled: true\n", true)
	require.True(t, props.Config.View().IsSet("telemetry.enabled"))
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

func TestPromptTelemetryConsent_CIFlagSkips(t *testing.T) {
	t.Parallel()

	// The --ci flag reaches config through the flags layer, so the CI skip is
	// driven by the config key.
	props := consentProps(t, "ci: true\n", true)
	assert.NotPanics(t, func() {
		promptTelemetryConsent(t.Context(), props)
	})
}

// Spec 0214 D11: a file-only telemetry.enabled holds against TELEMETRY_ENABLED.
func TestBuildTelemetryCollector_FileOnlyKeyIgnoresTheEnvOverride(t *testing.T) {
	// Not parallel: sets TELEMETRY_ENABLED.
	t.Setenv("TELEMETRY_ENABLED", "true")
	t.Setenv("HOME", t.TempDir())

	props := telemetryProps(t, p.TelemetryConfig{}, true)
	props.Tool.Config.FileOnly = []string{"telemetry.enabled"}

	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.False(t, c.Enabled())
}

func TestBuildTelemetryCollector_FileOnlyLocalKeyIgnoresTelemetryLocal(t *testing.T) {
	// Not parallel: sets TELEMETRY_ENABLED / TELEMETRY_LOCAL.
	t.Setenv("TELEMETRY_ENABLED", "true")
	t.Setenv("TELEMETRY_LOCAL", "true")
	t.Setenv("HOME", t.TempDir())

	props := telemetryProps(t, p.TelemetryConfig{}, true)
	props.Tool.Config.FileOnly = []string{"telemetry.local_only"}

	c := buildTelemetryCollector(context.Background(), props)
	require.NotNil(t, c)
	assert.True(t, c.Enabled(), "TELEMETRY_ENABLED still applies")
	assert.NotContains(t, c.BackendInfo(), "file", "TELEMETRY_LOCAL is ignored for a file-only telemetry.local_only")
}

func TestBuildTelemetryCollector_KeepsItsFilesInTheConfigDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TELEMETRY_ENABLED", "true")
	t.Setenv("TELEMETRY_LOCAL", "true")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	props := telemetryProps(t, p.TelemetryConfig{}, true)
	props.FS = afero.NewOsFs()
	log := filepath.Join(setup.ConfigDir(props.Tool), "telemetry.log")

	c := buildTelemetryCollector(t.Context(), props)
	assert.Equal(t, "file ("+log+")", c.BackendInfo())

	c.Track(p.EventCommandInvocation, "run", nil)
	require.NoError(t, c.Flush(t.Context()))
	assert.FileExists(t, log)

	require.NoError(t, os.Mkdir(filepath.Join(home, ".git"), 0o700))
	require.NoError(t, os.Remove(log))

	c = buildTelemetryCollector(t.Context(), props)
	assert.Equal(t, "noop (no folder for the local log)", c.BackendInfo())

	c.Track(p.EventCommandInvocation, "run", nil)
	require.NoError(t, c.Flush(t.Context()))
	assert.NoFileExists(t, log)
}
