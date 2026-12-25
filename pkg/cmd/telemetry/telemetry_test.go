package telemetry_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	cmdtelemetry "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/telemetry"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// setupTestProps builds Props whose store is backed by a real temp config
// file, so enable/disable exercise the Apply write path end to end. Props.FS
// is a MemMapFs: the default-config-dir ensure lands there harmlessly rather
// than in the developer's real home directory.
func setupTestProps(t *testing.T) (*props.Props, string) {
	t.Helper()

	tmp := t.TempDir()
	cfgFile := filepath.Join(tmp, "config.yaml")

	require.NoError(t, os.WriteFile(cfgFile, []byte("telemetry:\n  enabled: false\n"), 0o600))

	store, err := config.NewStore(t.Context(), config.WithFiles(config.OS(), cfgFile))
	require.NoError(t, err)

	p := &props.Props{
		Tool:   props.Tool{Name: "test-tool"},
		Logger: logger.NewNoop(),
		Config: store,
		FS:     afero.NewMemMapFs(),
		// These tests exercise commands directly, bypassing the root bootstrap
		// that would otherwise default the collector; set the noop explicitly to
		// honour the always-non-nil Collector invariant.
		Collector: props.NoopCollector{},
	}

	return p, cfgFile
}

func TestEnableCmd(t *testing.T) {
	t.Parallel()

	p, cfgFile := setupTestProps(t)
	cmd := cmdtelemetry.NewCmdTelemetry(p)

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"enable"})

	require.NoError(t, cmd.Execute())
	assert.True(t, p.Config.View().GetBool("telemetry.enabled"), "telemetry.enabled should be true after enable")

	// The write edited the target document in place.
	data, err := os.ReadFile(cfgFile)
	require.NoError(t, err)
	assert.Contains(t, string(data), "enabled: true")
}

func TestDisableCmd(t *testing.T) {
	t.Parallel()

	p, cfgFile := setupTestProps(t)
	require.NoError(t, os.WriteFile(cfgFile, []byte("telemetry:\n  enabled: true\n"), 0o600))
	require.NoError(t, p.Config.Reload(t.Context()))

	cmd := cmdtelemetry.NewCmdTelemetry(p)
	cmd.SetArgs([]string{"disable"})

	require.NoError(t, cmd.Execute())
	assert.False(t, p.Config.View().GetBool("telemetry.enabled"), "telemetry.enabled should be false after disable")
}

func TestStatusCmd_Disabled(t *testing.T) {
	t.Parallel()

	p, _ := setupTestProps(t)

	cmd := cmdtelemetry.NewCmdTelemetry(p)

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"status"})

	require.NoError(t, cmd.Execute())
	assert.Contains(t, buf.String(), "disabled")
}

func TestStatusCmd_Enabled(t *testing.T) {
	t.Parallel()

	p, _ := setupTestProps(t)
	p.Config = testutil.StoreFromYAML(t, "telemetry:\n  enabled: true\n  local_only: false\n")

	cmd := cmdtelemetry.NewCmdTelemetry(p)

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"status"})

	require.NoError(t, cmd.Execute())
	assert.Contains(t, buf.String(), "enabled")
}

func TestStatusCmd_LocalOnly(t *testing.T) {
	t.Parallel()

	p, _ := setupTestProps(t)
	p.Config = testutil.StoreFromYAML(t, "telemetry:\n  enabled: true\n  local_only: true\n")

	cmd := cmdtelemetry.NewCmdTelemetry(p)

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"status"})

	require.NoError(t, cmd.Execute())
	assert.Contains(t, buf.String(), "local-only")
}

func TestStatusCmd_JSON(t *testing.T) {
	t.Parallel()

	p, _ := setupTestProps(t)
	p.Config = testutil.StoreFromYAML(t, "telemetry:\n  enabled: true\n  local_only: true\n")

	cmd := cmdtelemetry.NewCmdTelemetry(p)
	// --output is the root's persistent flag; the group under test has no root.
	cmd.PersistentFlags().String("output", "text", "")

	var buf bytes.Buffer

	cmd.SetOut(&buf)
	cmd.SetArgs([]string{"status", "--output", "json"})

	require.NoError(t, cmd.Execute())

	var envelope struct {
		Status  string `json:"status"`
		Command string `json:"command"`
		Data    struct {
			Enabled   bool   `json:"enabled"`
			LocalOnly bool   `json:"local_only"`
			MachineID string `json:"machine_id"`
			Backend   string `json:"backend"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &envelope), buf.String())
	assert.Equal(t, "success", envelope.Status)
	assert.Equal(t, "telemetry status", envelope.Command)
	assert.True(t, envelope.Data.Enabled)
	assert.True(t, envelope.Data.LocalOnly)
	assert.NotEmpty(t, envelope.Data.MachineID)
	assert.NotEmpty(t, envelope.Data.Backend)
}

func TestNewCmdTelemetry_ExcludingItTakesStatusOffMCP(t *testing.T) {
	t.Parallel()

	p, _ := setupTestProps(t)

	for _, excluded := range []bool{false, true} {
		cmd := cmdtelemetry.NewCmdTelemetry(p)
		if excluded {
			setup.ExcludeFromMCP(cmd)
		}

		status, _, err := cmd.Find([]string{"status"})
		require.NoError(t, err)
		assert.Equal(t, !excluded, setup.IsExposedToMCP(status))
	}
}

func TestResetCmd_RemovesTheLocalLog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	p, cfgFile := setupTestProps(t)
	p.Version = version.NewInfo("1.0.0", "", "")
	dir := setup.TelemetryDir(p.FS, p.Tool)
	require.NoError(t, os.MkdirAll(dir, 0o700))

	log := filepath.Join(dir, "telemetry.log")
	beside := filepath.Join(filepath.Dir(cfgFile), "telemetry.log")
	require.NoError(t, os.WriteFile(log, []byte("{}\n"), 0o600))
	require.NoError(t, os.WriteFile(beside, []byte("{}\n"), 0o600))

	cmd := cmdtelemetry.NewCmdTelemetry(p)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"reset"})

	require.NoError(t, cmd.Execute())
	assert.NoFileExists(t, log)
	assert.FileExists(t, beside, "a file beside another config file is not gtb's to remove")
}
