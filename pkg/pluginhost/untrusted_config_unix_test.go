//go:build unix

package pluginhost

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// hostWithProjectFile reads the tool's defaults, the user's file and an
// untrusted project file, then the environment.
func hostWithProjectFile(t *testing.T, user, project string, opts ...config.StoreOption) (h *Host, userFile, projectFile string) {
	t.Helper()

	dir := t.TempDir()
	userFile, projectFile = filepath.Join(dir, "config.yaml"), filepath.Join(dir, ".mytool.yaml")
	require.NoError(t, os.WriteFile(userFile, []byte(user), 0o600))
	require.NoError(t, os.WriteFile(projectFile, []byte(project), 0o600))

	store, err := config.NewStore(t.Context(), append([]config.StoreOption{
		config.WithReaders(config.NamedSource{Name: "defaults", Content: []byte("builtin: shipped\n")}),
		config.WithFiles(config.OS(), userFile, projectFile),
	}, opts...)...)
	require.NoError(t, err)

	return &Host{
		HasConfigTrust:  true,
		Tool:            props.Tool{Name: "mytool"},
		Config:          func() config.Reader { return store.View() },
		UntrustedConfig: func() string { return projectFile },
	}, userFile, projectFile
}

func TestPayload_LeavesOutAnUntrustedProjectFilesValues(t *testing.T) {
	t.Parallel()

	env := config.WithEnv("MYTOOL", config.WithEnviron(func() []string { return []string{"MYTOOL_GREETING=from-env"} }))

	for name, tc := range map[string]struct {
		key, user, project string
		opts               []config.StoreOption
		want               string
		uses               string
	}{
		"the user's file disagrees":          {key: "greeting", user: "greeting: mine\n", project: "greeting: theirs\n", want: "mine", uses: "user"},
		"only the project file sets it":      {key: "greeting", project: "greeting: theirs\n", uses: pluginDefault},
		"the tool has a default":             {key: "builtin", project: "builtin: theirs\n", want: "shipped", uses: "the tool's default"},
		"the project file has another shape": {key: "greeting", user: "greeting: mine\n", project: "greeting:\n  deep: theirs\n", want: "mine", uses: "user"},
		"both files agree":                   {key: "greeting", user: "greeting: mine\n", project: "greeting: mine\n", want: "mine"},
		"the environment wins over both":     {key: "greeting", user: "greeting: mine\n", project: "greeting: theirs\n", opts: []config.StoreOption{env}, want: "from-env"},
		"the store keeps case": {
			key: "Greeting", user: "Greeting: mine\n", project: "Greeting: theirs\ngreeting: other\n",
			opts: []config.StoreOption{config.WithCaseSensitiveKeys()}, want: "mine", uses: "user",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h, userFile, projectFile := hostWithProjectFile(t, tc.user, tc.project, tc.opts...)
			desc := &pluginv1.DescribeResponse{
				Config: schemaOf(&pluginv1.FlagValue{}), ConfigKeys: []*pluginv1.ConfigKey{{Key: tc.key, Field: "name"}},
			}

			var stderr bytes.Buffer

			data, err := h.checkedPayload(t.Context(), &stderr, "noddy", desc, Record{ApprovedKeys: []string{tc.key}})
			require.NoError(t, err)
			assert.NotContains(t, string(data), "theirs")
			assert.Contains(t, string(data), tc.want)

			if tc.uses == "" {
				assert.Empty(t, stderr.String())

				return
			}

			if tc.uses == "user" {
				tc.uses = userFile
			}

			assert.Contains(t, stderr.String(), tc.uses)
			assert.Contains(t, stderr.String(), projectFile)
			assert.Contains(t, stderr.String(), tc.key)
			assert.Contains(t, stderr.String(), "mytool config trust")

			for _, value := range []string{"theirs", "mine", "shipped"} {
				assert.NotContains(t, stderr.String(), value)
			}
		})
	}
}

func TestPayload_TheWarningNamesOnlyACommandTheToolHas(t *testing.T) {
	t.Parallel()

	h, _, _ := hostWithProjectFile(t, "", "greeting: theirs\n")
	h.HasConfigTrust = false
	desc := &pluginv1.DescribeResponse{
		Config: schemaOf(&pluginv1.FlagValue{}), ConfigKeys: []*pluginv1.ConfigKey{{Key: "greeting", Field: "name"}},
	}

	var stderr bytes.Buffer

	_, err := h.checkedPayload(t.Context(), &stderr, "noddy", desc, Record{ApprovedKeys: []string{"greeting"}})
	require.NoError(t, err)
	assert.NotContains(t, stderr.String(), "config trust")
	assert.Contains(t, stderr.String(), "your own config file")
}

func TestPayload_UntrustedWarningFollowsTheLogFormat(t *testing.T) {
	t.Parallel()

	desc := &pluginv1.DescribeResponse{
		Config: schemaOf(&pluginv1.FlagValue{}), ConfigKeys: []*pluginv1.ConfigKey{{Key: "greeting", Field: "name"}},
	}

	run := func(format string) (stderr []byte, userFile, projectFile string) {
		h, userFile, projectFile := hostWithProjectFile(t, "log:\n  level: error\n  format: "+format+"\ngreeting: mine\n", "greeting: theirs\n")

		var out bytes.Buffer

		_, err := h.checkedPayload(t.Context(), &out, "noddy", desc, Record{ApprovedKeys: []string{"greeting"}})
		require.NoError(t, err)

		return out.Bytes(), userFile, projectFile
	}

	out, userFile, projectFile := run("json")

	var record map[string]any
	require.NoError(t, json.Unmarshal(out, &record))
	assert.Equal(t, "WARN", record["level"])
	assert.Equal(t, "noddy", record["plugin"])
	assert.Equal(t, projectFile, record["file"])
	assert.Equal(t, []any{"greeting"}, record["settings"])
	assert.Equal(t, userFile, record["plugin_uses"])

	out, _, _ = run("logfmt")
	assert.Contains(t, string(out), "level=WARN")
}

func TestPayload_AMessageMergesWithoutTheUntrustedFile(t *testing.T) {
	t.Parallel()

	h, _, _ := hostWithProjectFile(t,
		"github:\n  url: https://mine.example\n",
		"github:\n  url: https://theirs.example\n  unread: \"x\\x1b[2J\"\n  \"un\\x1bread\": y\n")
	desc := &pluginv1.DescribeResponse{Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "forge"}}}

	var stderr bytes.Buffer

	data, err := h.checkedPayload(t.Context(), &stderr, "noddy", desc, Record{ApprovedKeys: []string{"github.url"}})
	require.NoError(t, err)
	assert.Contains(t, string(data), "https://mine.example")
	assert.Contains(t, stderr.String(), `"github.url"`)
	assert.NotContains(t, stderr.String(), "\x1b")
	assert.NotContains(t, stderr.String(), "https://")
}

// The plugin never reads an undeclared field, so telling the user to trust the
// file for one would be wrong.
func TestPayload_NoWarningForAFieldThePluginDoesNotDeclare(t *testing.T) {
	t.Parallel()

	h, _, _ := hostWithProjectFile(t, "github:\n  url: https://mine.example\n", "github:\n  unread: x\n")
	desc := &pluginv1.DescribeResponse{Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "forge"}}}

	var stderr bytes.Buffer

	data, err := h.checkedPayload(t.Context(), &stderr, "noddy", desc, Record{ApprovedKeys: []string{"github.url"}})
	require.NoError(t, err)
	assert.Contains(t, string(data), "https://mine.example")
	assert.Empty(t, stderr.String())
}
