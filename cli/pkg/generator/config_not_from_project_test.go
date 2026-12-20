package generator

import (
	"context"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"gitlab.com/phpboyscout/go-tool-base/cli/pkg/generator/templates"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

func renderRootWithNotFromProject(t *testing.T, patterns []string) string {
	t.Helper()

	src, err := renderRoot(t, templates.SkeletonRootData{
		Name: "guarded", Description: "a tool", Org: "acme", RepoName: "guarded", ConfigNotFromProject: patterns,
	})
	require.NoError(t, err)

	return src
}

// Spec 0231 D6: the root carries the list only when the manifest declares one.
func TestConfigNotFromProject_EmittedOnlyWhenDeclared(t *testing.T) {
	t.Parallel()

	assert.Contains(t, renderRootWithNotFromProject(t, []string{"accounts.**", "vault.token"}),
		`props.ConfigSpec{NotFromProject: []string{"accounts.**", "vault.token"}}`)
	assert.NotContains(t, renderRootWithNotFromProject(t, nil), "NotFromProject")
}

func TestConfigNotFromProject_SurvivesRegenerateProject(t *testing.T) {
	t.Parallel()

	const doc = `properties:
  name: guarded
  description: a tool
  config:
    not_from_project:
      - accounts.**
release_source:
  type: github
  host: github.com
  org: acme
  repo: guarded
`

	var m Manifest
	require.NoError(t, yaml.Unmarshal([]byte(doc), &m))
	require.Equal(t, []string{"accounts.**"}, m.Properties.Config.NotFromProject)

	src, err := renderRoot(t, buildSkeletonRootData(m, nil, nil))
	require.NoError(t, err)
	assert.Contains(t, src, `NotFromProject: []string{"accounts.**"}`)
}

func TestExtractProperties_ReadsTheNotFromProjectListBack(t *testing.T) {
	t.Parallel()

	fs := afero.NewMemMapFs()
	g := New(&props.Props{FS: fs, Logger: logger.NewNoop()}, &Config{Path: "/work"})

	for _, list := range [][]string{{"accounts.**", "a.*.c"}, nil} {
		path := "/work/pkg/cmd/root/cmd.go"
		require.NoError(t, afero.WriteFile(fs, path, []byte(renderRootWithNotFromProject(t, list)), 0o644))

		properties, _, err := g.extractProjectProperties(path)
		require.NoError(t, err)
		assert.Equal(t, list, properties.Config.NotFromProject)
	}
}

func TestValidateManifest_RefusesAMalformedNotFromProjectPattern(t *testing.T) {
	t.Parallel()

	err := validateManifestConfig(&ManifestProperties{Config: ManifestConfig{NotFromProject: []string{"accounts.**.x"}}})
	require.ErrorIs(t, err, props.ErrConfigNotFromProject)

	require.NoError(t, validateManifestConfig(&ManifestProperties{Config: ManifestConfig{NotFromProject: []string{"accounts.**"}}}))
}

func TestSetSetting_RefusesTheNotFromProjectList(t *testing.T) {
	t.Parallel()

	g, _, _ := newPerimeterTestProject(t, "properties:\n  name: mytool\n  config:\n    not_from_project:\n      - accounts.**\n"+
		"release_source:\n  type: github\n  backend: github\n  host: github.com\n  owner: org\n  repo: mytool\n"+
		"version:\n  gtb: v1.0.0\n  go: \"1.26\"\ncommands: []\n")

	for _, path := range []string{"config.not_from_project", "properties.config.not_from_project"} {
		require.ErrorIs(t, g.SetSetting(context.Background(), path, []string{"vault.**"}), ErrSettingReadOnly, path)
	}
}

func TestApplyAuthorSettings_KeepsTheNotFromProjectList(t *testing.T) {
	t.Parallel()

	m := &Manifest{Properties: ManifestProperties{Config: ManifestConfig{NotFromProject: []string{"accounts.**"}}}}

	cfg := SkeletonConfigFromManifest(*m)
	cfg.ConfigNotFromProject = nil
	require.NoError(t, ApplyAuthorSettingsTo(m, cfg))

	assert.Equal(t, []string{"accounts.**"}, m.Properties.Config.NotFromProject)
}
