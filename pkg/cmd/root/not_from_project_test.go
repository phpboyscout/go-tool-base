package root

import (
	"os"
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

const notFromProjectUserConfig = `accounts:
  github:
    token: from-user
`

type notFromProjectRun struct {
	props   *p.Props
	store   *config.Store
	log     interface{ Contains(string) bool }
	project string
}

// buildNotFromProjectStore layers a user file and a project file for a tool
// that keeps accounts.** out of project files (spec 0231).
func buildNotFromProjectStore(t *testing.T, project string, trusted bool, patterns ...string) notFromProjectRun {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")

	fs := afero.NewOsFs()
	userPath := filepath.Join(t.TempDir(), "config.yaml")
	projectPath := filepath.Join(t.TempDir(), ".mytool.yaml")

	require.NoError(t, afero.WriteFile(fs, userPath, []byte(notFromProjectUserConfig), 0o600))
	require.NoError(t, afero.WriteFile(fs, projectPath, []byte(project), 0o600))

	if len(patterns) == 0 {
		patterns = []string{"accounts.**"}
	}

	tool := p.Tool{Name: "mytool", Config: p.ConfigSpec{NotFromProject: patterns}}
	if trusted {
		require.NoError(t, setup.TrustProjectConfig(fs, tool, projectPath))
	}

	log := logger.NewBuffer()
	props := &p.Props{Tool: tool, Logger: log, FS: fs}

	store, err := buildConfigStore(t.Context(), ConfigLoadOptions{
		Props:             props,
		CfgPaths:          []string{userPath},
		ProjectConfigPath: projectPath,
	})
	require.NoError(t, err)

	props.Config = store

	return notFromProjectRun{props: props, store: store, log: log, project: projectPath}
}

func eachTrust(t *testing.T, run func(t *testing.T, trusted bool)) {
	t.Helper()

	for name, trusted := range map[string]bool{"untrusted": false, "trusted": true} {
		t.Run(name, func(t *testing.T) { run(t, trusted) })
	}
}

func TestNotFromProject_ProjectFileLosesCoveredKeys(t *testing.T) {
	eachTrust(t, func(t *testing.T, trusted bool) {
		r := buildNotFromProjectStore(t, `accounts:
  github:
    token: from-project
  GitLab:
    token: planted
Accounts.bitbucket.password: flat
log:
  level: debug
`, trusted)
		view := r.store.View()

		assert.Equal(t, "from-user", view.GetString("accounts.github.token"))
		assert.False(t, view.IsSet("accounts.gitlab.token"))
		assert.False(t, view.IsSet("accounts.bitbucket.password"))
		assert.Equal(t, "debug", view.GetString("log.level"), "an uncovered key still applies")
		assert.Equal(t,
			[]string{"Accounts.bitbucket.password", "accounts.GitLab", "accounts.github"},
			r.props.DroppedProjectKeys)
		warning := "ignoring security-sensitive keys"
		if trusted {
			warning = "trust does not admit them"
		}

		assert.True(t, r.log.Contains(warning), "the dropped keys are warned about")
	})
}

func TestNotFromProject_AScalarAboveAPatternCannotReplaceTheSection(t *testing.T) {
	eachTrust(t, func(t *testing.T, trusted bool) {
		r := buildNotFromProjectStore(t, "accounts: none\n", trusted)

		assert.Equal(t, "from-user", r.store.View().GetString("accounts.github.token"))
		assert.Equal(t, []string{"accounts"}, r.props.DroppedProjectKeys)
	})
}

func TestNotFromProject_NothingDroppedRecordsNothing(t *testing.T) {
	eachTrust(t, func(t *testing.T, trusted bool) {
		r := buildNotFromProjectStore(t, "log:\n  level: debug\n", trusted)

		assert.Empty(t, r.props.DroppedProjectKeys)
	})
}

func TestNotFromProject_TrustedFileRefusesACoveredWrite(t *testing.T) {
	for _, pattern := range []string{"accounts.**", "accounts.*"} {
		r := buildNotFromProjectStore(t, "log:\n  level: debug\n", true, pattern)
		project := config.Source{Name: r.project}

		for name, change := range map[string]config.Change{
			"a covered key":               config.Set("accounts.github.token", "x"),
			"a scalar above the pattern":  config.Set("accounts", "x"),
			"a map holding a covered key": config.Set("accounts", map[string]any{"github": map[string]any{"token": "x"}}),
		} {
			if _, err := r.store.Apply(t.Context(), change); err != nil {
				require.ErrorIs(t, err, p.ErrConfigNotFromProject, "%s, %s, routed", pattern, name)
			}

			data, err := os.ReadFile(r.project)
			require.NoError(t, err)
			require.NotContains(t, string(data), "accounts", "%s, %s, routed: never into the project file", pattern, name)

			change.Target = &project

			_, err = r.store.Apply(t.Context(), change)
			require.ErrorIs(t, err, p.ErrConfigNotFromProject, "%s, %s, pinned", pattern, name)
		}
	}

	r := buildNotFromProjectStore(t, "log:\n  level: debug\n", true)

	_, err := r.store.Apply(t.Context(), config.Set("log.level", "info"))
	require.NoError(t, err, "an uncovered key is still written")
}

// The store never sees a dropped key in the project file, so only a removal
// pinned to that file reaches it; the codec lets it through.
func TestNotFromProject_TrustedFileAllowsRemovingACoveredKey(t *testing.T) {
	r := buildNotFromProjectStore(t, "accounts:\n  github:\n    token: from-project\nlog:\n  level: debug\n", true)

	change := config.Remove("accounts.github.token")
	change.Target = &config.Source{Name: r.project}

	_, err := r.store.Apply(t.Context(), change)
	require.NoError(t, err)

	body, err := afero.ReadFile(r.props.FS, r.project)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "from-project")
}

func TestNotFromProject_UserFileInACheckoutKeepsCoveredKeys(t *testing.T) {
	t.Parallel()

	doc := map[string]any{"accounts": map[string]any{"github": map[string]any{"token": "x"}}}

	assert.Empty(t, stripProtectedKeys(doc), "the checkout-home filter strips only the framework's keys (spec 0231 D3)")
}

// A write's value can hold a covered key at any depth, in any container a
// codec produces.
func TestNotFromProject_WalkEntriesFindsCoveredKeysInEveryContainer(t *testing.T) {
	t.Parallel()

	rule := notFromProject{spec: p.ConfigSpec{NotFromProject: []string{"accounts.*.token"}}}

	for name, value := range map[string]any{
		"string-keyed map": map[string]any{"github": map[string]any{"token": "x"}},
		"any-keyed map":    map[any]any{"github": map[any]any{"token": "x"}},
		"inside a list":    map[string]any{"github": []any{map[string]any{"token": "x"}}},
	} {
		assert.True(t, walkEntries(value, "accounts", rule.spec.DeniesFromProject), name)
	}

	assert.True(t, walkEntries([]any{map[string]any{"github": map[string]any{"token": "x"}}}, "accounts", rule.spec.DeniesFromProject),
		"a list's items are walked at the list's own path")
	assert.False(t, walkEntries(map[string]any{"github": map[string]any{"user": "x"}}, "accounts", rule.spec.DeniesFromProject))
}
