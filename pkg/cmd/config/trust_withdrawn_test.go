package config_test

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	config "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/config"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const trustedProject = "log:\n  level: info\nanthropic:\n  api:\n    key: sk-ant-literal\n"

func TestAWriteThatWithdrawsTrustSaysSo(t *testing.T) {
	for name, tc := range map[string]struct {
		cmd       func(*props.Props) *cobra.Command
		args      []string
		untrusted bool
		says      bool
	}{
		"set": {
			cmd:  func(p *props.Props) *cobra.Command { return config.NewCmdSet(p, nil) },
			args: []string{"log.level", "debug"}, says: true,
		},
		"set to the same value": {
			cmd:  func(p *props.Props) *cobra.Command { return config.NewCmdSet(p, nil) },
			args: []string{"log.level", "info"},
		},
		"set in a file nobody trusted": {
			cmd:  func(p *props.Props) *cobra.Command { return config.NewCmdSet(p, nil) },
			args: []string{"log.level", "debug"}, untrusted: true,
		},
		"unset": {
			cmd:  config.NewCmdUnset,
			args: []string{"anthropic.api.key"}, says: true,
		},
		"edit": {
			cmd: func(p *props.Props) *cobra.Command {
				return config.NewCmdEdit(atATerminal(p), config.WithEditorRunner(fakeEditor(p.FS, "log:\n  level: warn\n")))
			},
			says: true,
		},
		"migrate-credentials": {
			cmd:  func(p *props.Props) *cobra.Command { return config.NewCmdMigrate(p) },
			args: []string{"--yes", "--skip-verify", "--target=env"}, says: true,
		},
		"migrate-credentials as a dry run": {
			cmd:  func(p *props.Props) *cobra.Command { return config.NewCmdMigrate(p) },
			args: []string{"--dry-run", "--target=env"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())

			p, _, path := projectLocalConfig(t, trustedProject)
			if !tc.untrusted {
				require.NoError(t, setup.TrustProjectConfig(p.FS, p.Tool, path))
			}

			cmd := tc.cmd(p)

			var out, stderr bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&stderr)
			cmd.SetArgs(tc.args)
			require.NoError(t, cmd.ExecuteContext(t.Context()))

			trusted, err := setup.IsProjectConfigTrusted(p.FS, p.Tool, path)
			require.NoError(t, err)
			assert.Equal(t, !tc.says && !tc.untrusted, trusted)

			if !tc.says {
				assert.NotContains(t, stderr.String(), "trusted")

				return
			}

			assert.Contains(t, stderr.String(), path+" has changed, so it is no longer trusted")
			assert.Contains(t, stderr.String(), `run "tool config trust"`)
			assert.NotContains(t, out.String(), "trusted")
		})
	}
}
