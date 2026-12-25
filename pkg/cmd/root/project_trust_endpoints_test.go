package root

import (
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const ownConfig = `update:
  require_signature: true
gitlab:
  url:
    api: https://git.own.test/api/v4
  auth:
    env: OWN_TOKEN
ai:
  provider: claude
  base_url: https://ai.own.test
telemetry:
  local_only: true
`

// projectOverOwn builds the store over the user's ownConfig and an untrusted
// project file holding src.
func projectOverOwn(t *testing.T, src string, trusted bool) (*p.Props, *config.View, interface{ Contains(string) bool }) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	fs, dir, log := afero.NewOsFs(), t.TempDir(), logger.NewBuffer()
	own, project := filepath.Join(dir, "config.yaml"), filepath.Join(dir, ".mytool.yaml")
	require.NoError(t, afero.WriteFile(fs, own, []byte(ownConfig), 0o600))
	require.NoError(t, afero.WriteFile(fs, project, []byte(src), 0o600))

	props := &p.Props{Tool: styledTool(p.ConfigDirXDG), Logger: log, FS: fs}

	if trusted {
		require.NoError(t, setup.TrustProjectConfig(fs, props.Tool, project))
	}

	store, err := buildConfigStore(t.Context(), ConfigLoadOptions{
		Props: props, AllowEmpty: true, CfgPaths: []string{own}, ProjectConfigPath: project,
	})
	require.NoError(t, err)

	props.Config = store

	return props, store.View(), log
}

func TestUntrustedProject_AddressesNeedTrust(t *testing.T) {
	rows := []struct{ src, key, project string }{
		{"gitlab: {url: {api: 'http://project'}}", "gitlab.url.api", "http://project"},
		{"GitLab: {URL: {API: 'http://project'}}", "gitlab.url.api", "http://project"},
		{"gitlab: {work: {url: {api: 'http://project'}}}", "gitlab.work.url.api", "http://project"},
		{"github: {url: {upload: 'http://project'}}", "github.url.upload", "http://project"},
		{"gitea: {url: {api: 'http://project'}}", "gitea.url.api", "http://project"},
		{"codeberg: {url: {api: 'http://project'}}", "codeberg.url.api", "http://project"},
		{"direct: {url_template: 'http://project'}", "direct.url_template", "http://project"},
		{"vcs: {provider: project}", "vcs.provider", "project"},
		{"ai: {provider: project}", "ai.provider", "project"},
		{"ai: {base_url: 'https://project'}", "ai.base_url", "https://project"},
		{"ai: {project: project}", "ai.project", "project"},
		{"ai: {fallback: {enabled: project}}", "ai.fallback.enabled", "project"},
		{"ai: {claude: {local: project}}", "ai.claude.local", "project"},
		{"telemetry: {endpoint: 'https://project'}", "telemetry.endpoint", "https://project"},
		{"telemetry: {logs: {endpoint: 'https://project'}}", "telemetry.logs.endpoint", "https://project"},
		{"telemetry: {local_only: project}", "telemetry.local_only", "project"},
		{"ci: 'true'", "ci", "true"},
		{"update: {check_interval: 876000h}", "update.check_interval", "876000h"},
		{"update: {checksum_asset_name: project}", "update.checksum_asset_name", "project"},
		{"update: {signature_asset_name: project}", "update.signature_asset_name", "project"},
	}

	for _, row := range rows {
		t.Run(row.src, func(t *testing.T) {
			_, view, log := projectOverOwn(t, row.src, false)
			assert.NotEqual(t, row.project, view.GetString(row.key))
			assert.True(t, log.Contains("ignoring security-sensitive keys"))

			_, view, _ = projectOverOwn(t, row.src, true)
			assert.Equal(t, row.project, view.GetString(row.key), "a trusted file still sets it")
		})
	}
}

// A bare section replaces every key beneath it, so it would undo the user's
// own protected settings without naming one.
func TestUntrustedProject_BareSectionKeepsTheUsersOwnSettings(t *testing.T) {
	for _, section := range []string{"update", "gitlab", "ai", "telemetry"} {
		for _, value := range []string{"", " x", " []", " false"} {
			t.Run(section+value, func(t *testing.T) {
				_, view, log := projectOverOwn(t, section+":"+value+"\nlog: {level: debug}\n", false)

				assert.True(t, view.GetBool("update.require_signature"))
				assert.Equal(t, "https://git.own.test/api/v4", view.GetString("gitlab.url.api"))
				assert.Equal(t, "OWN_TOKEN", view.GetString("gitlab.auth.env"))
				assert.Equal(t, "https://ai.own.test", view.GetString("ai.base_url"))
				assert.True(t, view.GetBool("telemetry.local_only"))
				assert.Equal(t, "debug", view.GetString("log.level"))
				assert.True(t, log.Contains("ignoring security-sensitive keys"))
			})
		}
	}
}

func TestUntrustedProject_WorkflowKeysStillApply(t *testing.T) {
	_, view, log := projectOverOwn(t, "ai: {model: m, request_timeout: 9s}\nserver: {url: 'http://localhost'}\nlog: {format: json}\n", false)

	assert.Equal(t, "m", view.GetString("ai.model"))
	assert.Equal(t, "9s", view.GetString("ai.request_timeout"))
	assert.Equal(t, "http://localhost", view.GetString("server.url"), "only a forge's address is protected")
	assert.Equal(t, "json", view.GetString("log.format"))
	assert.False(t, log.Contains("ignoring security-sensitive keys"))
}
