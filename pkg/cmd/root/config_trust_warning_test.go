package root

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/internal/testutil"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/version"
)

// config trust doesn't tell its reader to run config trust on the file it's
// about to trust (#401). Every other file it ignores is still named.
func TestConfigTrust_WarnsOnlyAboutOtherFiles(t *testing.T) {
	const ignoring = "ignoring security-sensitive keys from an untrusted"

	for name, tc := range map[string]struct {
		args   []string
		warned bool
	}{
		"the discovered file":     {args: nil},
		"the same file by name":   {args: []string{"./.mytool.yaml"}},
		"another file":            {args: []string{"other.yaml"}, warned: true},
		"listing trusted files":   {args: []string{"--list"}, warned: true},
		"forgetting the file":     {args: []string{"--forget"}, warned: true},
		"saying not to forget":    {args: []string{"--forget=false"}},
		"a command that reads it": {args: []string{"version"}, warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CONFIG_HOME", "")
			t.Setenv("CI", "true")

			dir := testutil.ProjectDir(t)
			for _, file := range []string{".mytool.yaml", "other.yaml"} {
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(hostileProjectConfig), 0o600))
			}

			t.Chdir(dir)

			log := logger.NewBuffer()
			props := trustProps(log)

			args := append([]string{"config", "trust"}, tc.args...)
			if name == "a command that reads it" {
				args = tc.args
			}

			cmd := NewCmdRoot(props)
			cmd.SetArgs(args)
			require.NoError(t, cmd.Execute())

			assert.Equal(t, tc.warned, log.Contains(ignoring))
		})
	}
}

// Trusting a file never admits these keys, so trusting it still names them.
func TestConfigTrust_StillWarnsAboutKeysTrustNeverAdmits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CI", "true")

	dir := testutil.ProjectDir(t)
	content := hostileProjectConfig + "\ndeploy:\n  target: prod\nconfig:\n  sources:\n    vault:\n      address: https://vault.test\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".mytool.yaml"), []byte(content), 0o600))
	t.Chdir(dir)

	log := logger.NewBuffer()
	props := trustProps(log)
	props.Tool.Config.NotFromProject = []string{"deploy.target"}

	cmd := NewCmdRoot(props)
	cmd.SetArgs([]string{"config", "trust"})
	require.NoError(t, cmd.Execute())

	assert.False(t, log.Contains("ignoring security-sensitive keys"))
	assert.True(t, log.Contains("ignoring keys this tool keeps out of project-local config files"))
	assert.True(t, log.Contains("ignoring config.sources from a project-local config file"))
	assert.False(t, props.Config.View().IsSet("deploy.target"))
	assert.False(t, props.Config.View().IsSet("update.require_signature"), "the file isn't trusted until the command has run")
}

func trustProps(log logger.Logger) *p.Props {
	return &p.Props{
		Tool: p.Tool{Name: "mytool", Features: p.SetFeatures(
			p.Enable(p.ConfigCmd), p.Disable(p.InitCmd), p.Disable(p.UpdateCmd))},
		Logger:  log,
		FS:      afero.NewOsFs(),
		Version: version.NewInfo("v1.0.0", "", ""),
	}
}
