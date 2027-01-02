package telemetry

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func statusOutput(t *testing.T, p *props.Props, args ...string) string {
	t.Helper()

	p.Logger, p.Collector = logger.NewNoop(), props.NoopCollector{}

	var out bytes.Buffer

	cmd := NewCmdTelemetry(p)
	// --output is the root's persistent flag; the group under test has no root.
	cmd.PersistentFlags().String("output", "text", "")
	cmd.SetOut(&out)
	cmd.SetArgs(append([]string{"status"}, args...))
	require.NoError(t, cmd.Execute())

	return out.String()
}

func TestStatus_NamesTheVariableThatDecides(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "true")
	t.Setenv(setup.EnvTelemetryLocal, "true")

	p := &props.Props{Config: cfgWith(t, "telemetry:\n  enabled: false\n")}

	assert.Contains(t, statusOutput(t, p),
		"Telemetry: enabled (local-only)\nTurned on by: TELEMETRY_ENABLED\nLocal-only turned on by: TELEMETRY_LOCAL\n")

	out := statusOutput(t, p, "--output", "json")
	assert.Contains(t, out, `"enabled_by": "TELEMETRY_ENABLED"`)
	assert.Contains(t, out, `"local_only_by": "TELEMETRY_LOCAL"`)
}

func TestStatus_SaysNothingOfLocalOnlyWhileTelemetryIsOff(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "false")
	t.Setenv(setup.EnvTelemetryLocal, "true")

	out := statusOutput(t, &props.Props{Config: cfgWith(t, "telemetry:\n  enabled: true\n")})

	assert.Contains(t, out, "Telemetry: disabled\nTurned off by: TELEMETRY_ENABLED\nMachine ID")
}

func TestStatus_NamesNothingWhenConfigDecides(t *testing.T) {
	t.Parallel()

	p := &props.Props{Config: cfgWith(t, "telemetry:\n  enabled: true\n")}

	assert.NotContains(t, statusOutput(t, p), "by:")
	assert.NotContains(t, statusOutput(t, p, "--output", "json"), "_by")
}

func TestStatus_NamesTheAuthorWhoForcesTelemetryOn(t *testing.T) {
	t.Parallel()

	p := &props.Props{Config: cfgWith(t, "{}\n"), Tool: props.Tool{Telemetry: props.TelemetryConfig{ForceEnabled: true}}}

	assert.Contains(t, statusOutput(t, p), "Telemetry: enabled\nTurned on by: the tool's author\n")
}

func TestChecks_FollowTheVariablesOverConfig(t *testing.T) {
	// A bad address fails the check, so a skip proves nothing was tried.
	props := func(content string) *props.Props {
		return &props.Props{
			Config: cfgWith(t, content), Collector: props.NoopCollector{},
			Tool: props.Tool{Telemetry: props.TelemetryConfig{Endpoint: "http://%zz"}},
		}
	}

	t.Run("off", func(t *testing.T) {
		t.Setenv(setup.EnvTelemetryEnabled, "false")

		p := props("telemetry:\n  enabled: true\n")
		assert.Equal(t, "skip", checkTelemetryStatus(t.Context(), p).Status)
		assert.Equal(t, "skip", checkTelemetryConnectivity(t.Context(), p).Status)
	})

	t.Run("on", func(t *testing.T) {
		t.Setenv(setup.EnvTelemetryEnabled, "true")

		p := props("telemetry:\n  enabled: false\n")
		assert.Equal(t, "pass", checkTelemetryStatus(t.Context(), p).Status)
		assert.Equal(t, "fail", checkTelemetryConnectivity(t.Context(), p).Status)
	})

	t.Run("local-only", func(t *testing.T) {
		t.Setenv(setup.EnvTelemetryLocal, "true")

		p := props("telemetry:\n  enabled: true\n")
		assert.Equal(t, "local-only, nothing is sent", checkTelemetryConnectivity(t.Context(), p).Message)
	})
}
