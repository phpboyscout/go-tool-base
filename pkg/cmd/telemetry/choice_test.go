package telemetry

import (
	"bytes"
	"strings"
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

func TestTurningOff_NamesWhatKeepsTelemetryOn(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"disable", "reset"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			store, err := config.NewStore(t.Context(),
				config.WithFiles(configafero.Wrap(afero.NewMemMapFs()), "/home/user/.mytool/config.yaml"),
				config.WithEnv("MYTOOL", config.WithEnviron(func() []string { return []string{"MYTOOL_TELEMETRY_ENABLED=true"} })))
			require.NoError(t, err)

			p := &props.Props{
				Tool: props.Tool{Name: "mytool"}, Logger: logger.NewNoop(), Config: store,
				FS: afero.NewMemMapFs(), Collector: props.NoopCollector{},
			}

			var out bytes.Buffer

			cmd := NewCmdTelemetry(p)
			cmd.SetOut(&out)
			cmd.SetArgs([]string{command})
			require.NoError(t, cmd.Execute())

			assert.Contains(t, out.String(), "telemetry is still on here: MYTOOL_TELEMETRY_ENABLED turns it on.")
			assert.NotContains(t, out.String(), "Telemetry disabled")
		})
	}
}

func TestDisable_NamesConfigTrustOnlyWhenTheToolHasIt(t *testing.T) {
	t.Parallel()

	const own, project = "/home/user/.mytool/config.yaml", "/work/repo/.mytool.yaml"

	for name, feature := range map[string]props.FeatureState{
		"with config":    props.Enable(props.ConfigCmd),
		"without config": props.Disable(props.ConfigCmd),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fs := afero.NewMemMapFs()
			require.NoError(t, afero.WriteFile(fs, project, []byte("telemetry:\n  enabled: true\n"), 0o600))

			store, err := config.NewStore(t.Context(), config.WithFiles(configafero.Wrap(fs), own, project))
			require.NoError(t, err)

			tool := props.Tool{Name: "mytool", Features: props.SetFeatures(feature)}
			p := &props.Props{Tool: tool, Logger: logger.NewNoop(), Config: store, FS: fs}
			require.NoError(t, setup.TrustProjectConfig(fs, tool, project))

			var out bytes.Buffer

			require.NoError(t, setTelemetryEnabled(t.Context(), p, false, &out))

			assert.Contains(t, out.String(), "no longer trusted")
			assert.Equal(t, name == "with config", bytes.Contains(out.Bytes(), []byte("mytool config trust")))
		})
	}
}

func TestTurningOff_NamesTheVariableReadOutsideTheStore(t *testing.T) {
	t.Setenv(setup.EnvTelemetryEnabled, "true")

	for _, command := range []string{"disable", "reset"} {
		t.Run(command, func(t *testing.T) {
			out := runOver(t, map[string]string{}, command)

			assert.Contains(t, out, "telemetry is still on here: TELEMETRY_ENABLED turns it on.")
			assert.NotContains(t, out, "Telemetry disabled")
		})
	}
}

func TestEnable_SaysItNeverChangesAProjectFile(t *testing.T) {
	t.Parallel()

	out := runOver(t, map[string]string{"/work/repo/.mytool.yaml": "telemetry:\n  enabled: false\n"}, "enable")

	assert.Contains(t, out, "/work/repo/.mytool.yaml turns it off, and this command never changes a project file.")
}

// runOver runs a telemetry subcommand over the user's own file and then content.
func runOver(t *testing.T, content map[string]string, command string) string {
	t.Helper()

	fs, files := afero.NewMemMapFs(), []string{"/home/user/.mytool/config.yaml"}
	for path, text := range content {
		require.NoError(t, afero.WriteFile(fs, path, []byte(text), 0o600))

		files = append(files, path)
	}

	store, err := config.NewStore(t.Context(), config.WithFiles(configafero.Wrap(fs), files...))
	require.NoError(t, err)

	p := &props.Props{
		Tool: props.Tool{Name: "mytool"}, Logger: logger.NewNoop(), Config: store, FS: fs, Collector: props.NoopCollector{},
	}

	var out bytes.Buffer

	cmd := NewCmdTelemetry(p)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{command})
	require.NoError(t, cmd.Execute())

	return out.String()
}

func TestReset_SaysEachThingOnce(t *testing.T) {
	t.Parallel()

	out := runOver(t, map[string]string{}, "reset")

	assert.Contains(t, out, "Local telemetry data cleared.\nTelemetry disabled.\n")
	assert.Equal(t, 1, strings.Count(out, "Telemetry disabled."))
}
