package setup_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

func TestResolveTelemetry(t *testing.T) {
	const on, off = "telemetry:\n  enabled: true\n  local_only: true\n", "telemetry:\n  enabled: false\n  local_only: false\n"

	for name, tt := range map[string]struct {
		config   string
		env      map[string]string
		forced   bool
		fileOnly []string
		want     setup.TelemetryState
	}{
		"nothing set":     {config: "{}\n"},
		"config turns on": {config: on, want: setup.TelemetryState{Enabled: true, LocalOnly: true}},
		"variables beat config on": {
			config: on, env: map[string]string{setup.EnvTelemetryEnabled: "false", setup.EnvTelemetryLocal: "false"},
			want: setup.TelemetryState{EnabledBy: "TELEMETRY_ENABLED", LocalOnlyBy: "TELEMETRY_LOCAL"},
		},
		"variables beat config off": {
			config: off, env: map[string]string{setup.EnvTelemetryEnabled: "1", setup.EnvTelemetryLocal: "true"},
			want: setup.TelemetryState{Enabled: true, EnabledBy: "TELEMETRY_ENABLED", LocalOnly: true, LocalOnlyBy: "TELEMETRY_LOCAL"},
		},
		"not a boolean is off": {
			config: on, env: map[string]string{setup.EnvTelemetryEnabled: "maybe"},
			want: setup.TelemetryState{EnabledBy: "TELEMETRY_ENABLED", LocalOnly: true, NotUnderstood: []string{"TELEMETRY_ENABLED"}},
		},
		"local-only that is not a boolean is on": {
			config: "telemetry:\n  enabled: true\n", env: map[string]string{setup.EnvTelemetryLocal: "yes"},
			want: setup.TelemetryState{Enabled: true, LocalOnly: true, LocalOnlyBy: "TELEMETRY_LOCAL", NotUnderstood: []string{"TELEMETRY_LOCAL"}},
		},
		"an empty local-only keeps events on the machine": {
			config: on, env: map[string]string{setup.EnvTelemetryLocal: ""},
			want: setup.TelemetryState{Enabled: true, LocalOnly: true, LocalOnlyBy: "TELEMETRY_LOCAL", NotUnderstood: []string{"TELEMETRY_LOCAL"}},
		},
		"a misread local-only does not matter while telemetry is off": {
			config: off, env: map[string]string{setup.EnvTelemetryLocal: "yes"},
			want: setup.TelemetryState{LocalOnly: true, LocalOnlyBy: "TELEMETRY_LOCAL"},
		},
		"a misread variable does not matter when the author decides": {
			config: off, forced: true, env: map[string]string{setup.EnvTelemetryEnabled: "maybe"},
			want: setup.TelemetryState{Enabled: true, EnabledBy: setup.TelemetryDecidedByAuthor},
		},
		"the author beats the variable": {
			config: off, forced: true, env: map[string]string{setup.EnvTelemetryEnabled: "false"},
			want: setup.TelemetryState{Enabled: true, EnabledBy: setup.TelemetryDecidedByAuthor},
		},
		"a file-only key ignores the variable": {
			config: on, fileOnly: []string{"telemetry.**"},
			env:  map[string]string{setup.EnvTelemetryEnabled: "false", setup.EnvTelemetryLocal: "false"},
			want: setup.TelemetryState{Enabled: true, LocalOnly: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			tool := props.Tool{Name: "mytool", Telemetry: props.TelemetryConfig{ForceEnabled: tt.forced}}
			tool.Config.FileOnly = tt.fileOnly

			assert.Equal(t, tt.want, setup.ResolveTelemetry(&props.Props{Tool: tool, Config: testutil.StoreFromYAML(t, tt.config)}))
		})
	}
}
