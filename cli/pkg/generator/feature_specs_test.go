package generator

import (
	"path/filepath"
	"testing"

	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// described is a feature that describes its scaffold with whatever spec a
// test gives it.
type described struct {
	id   props.FeatureID
	spec scaffold.Spec
}

func (d described) Descriptor() props.FeatureDescriptor {
	return props.FeatureDescriptor{ID: d.id, Kind: props.KindLink}
}

func (described) Options() []scaffold.Option { return nil }

func (d described) Spec(map[string]string) (scaffold.Spec, error) { return d.spec, nil }

var hostFeature = described{id: "host", spec: scaffold.Spec{
	Commands: []string{"plugins"},
	Files: []scaffold.File{
		{Path: "internal/{{.Name}}keys/keys.go", Body: "package {{.Name}}keys // {{.ModulePath}}\n"},
		{Path: "internal/{{.Name}}keys/plugins/.gitkeep"},
	},
	Consts: []scaffold.Const{{Name: "hostKeySource", Value: "embedded"}},
}}

func on(id props.FeatureID) ManifestFeature  { return ManifestFeature{Name: string(id), Enabled: true} }
func off(id props.FeatureID) ManifestFeature { return ManifestFeature{Name: string(id)} }

func TestFeatureSpecs_AreTheEnabledFeatures(t *testing.T) {
	t.Parallel()

	specs, err := featureSpecs([]scaffold.Feature{hostFeature}, []ManifestFeature{on("host")})
	require.NoError(t, err)
	assert.Equal(t, []scaffold.Spec{hostFeature.spec}, specs)

	specs, err = featureSpecs([]scaffold.Feature{hostFeature}, []ManifestFeature{off("host")})
	require.NoError(t, err)
	assert.Empty(t, specs)
}

func TestFeatureSpecs_RefusesAnInvalidSpec(t *testing.T) {
	t.Parallel()

	bad := described{id: "bad", spec: scaffold.Spec{Consts: []scaffold.Const{{Name: "not-a-name", Value: true}}}}

	_, err := featureSpecs([]scaffold.Feature{bad}, []ManifestFeature{on("bad")})
	assert.ErrorIs(t, err, scaffold.ErrInvalidSpec)
}

func TestFeatureSpecs_RefusesTwoFeaturesClaimingOneThing(t *testing.T) {
	t.Parallel()

	tests := map[string]scaffold.Spec{
		"a constant": {Consts: []scaffold.Const{{Name: "hostKeySource", Value: "other"}}},
		"a file":     {Files: []scaffold.File{{Path: "internal/{{.Name}}keys/keys.go"}}},
		"a command":  {Commands: []string{"plugins"}},
	}

	for name, spec := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rival := described{id: "rival", spec: spec}
			_, err := featureSpecs([]scaffold.Feature{hostFeature, rival}, []ManifestFeature{on("host"), on("rival")})
			assert.ErrorIs(t, err, ErrSpecConflict)
		})
	}

	field := func(id props.FeatureID) described {
		return described{id: id, spec: scaffold.Spec{ToolFields: []scaffold.ToolField{{
			Field: "MCP", Type: "MCPConfig", Values: []scaffold.FieldValue{{Name: "Mode", PropsConst: "MCPDirect"}},
		}}}}
	}

	_, err := featureSpecs([]scaffold.Feature{field("a"), field("b")}, []ManifestFeature{on("a"), on("b")})
	assert.ErrorIs(t, err, ErrSpecConflict, "two features setting one sub-field")
}

func newFeatureFilesGenerator(t *testing.T) (*Generator, afero.Fs) {
	t.Helper()

	fsys := afero.NewMemMapFs()
	g := New(&props.Props{FS: fsys, Logger: logger.NewNoop(), Config: emptyTestStore(t)}, &Config{Path: "/p"})

	return g, fsys
}

func TestSyncFeatureFiles_FollowsTheManifest(t *testing.T) {
	t.Parallel()

	g, fsys := newFeatureFilesGenerator(t)
	vars := scaffold.Vars{Name: "widget", ModulePath: "example.com/widget"}
	descriptions := []scaffold.Feature{hostFeature}

	require.NoError(t, g.syncFeatureFiles(vars, descriptions, []ManifestFeature{on("host")}))

	body, err := afero.ReadFile(fsys, "/p/internal/widgetkeys/keys.go")
	require.NoError(t, err)
	assert.Equal(t, "package widgetkeys // example.com/widget\n", string(body))

	kept, err := afero.Exists(fsys, "/p/internal/widgetkeys/plugins/.gitkeep")
	require.NoError(t, err)
	assert.True(t, kept)

	require.NoError(t, g.syncFeatureFiles(vars, descriptions, []ManifestFeature{off("host")}))

	gone, err := afero.Exists(fsys, "/p/internal/widgetkeys")
	require.NoError(t, err)
	assert.False(t, gone, "a disabled feature's files and the directories they leave empty go")
}

func TestSyncFeatureFiles_LeavesAnIgnoredFile(t *testing.T) {
	t.Parallel()

	g, fsys := newFeatureFilesGenerator(t)
	require.NoError(t, afero.WriteFile(fsys, filepath.Join("/p", ".gtb", "ignore"), []byte("internal/widgetkeys/keys.go\n"), 0o644))
	require.NoError(t, afero.WriteFile(fsys, "/p/internal/widgetkeys/keys.go", []byte("mine\n"), 0o644))

	vars := scaffold.Vars{Name: "widget", ModulePath: "example.com/widget"}
	require.NoError(t, g.syncFeatureFiles(vars, []scaffold.Feature{hostFeature}, []ManifestFeature{on("host")}))

	body, err := afero.ReadFile(fsys, "/p/internal/widgetkeys/keys.go")
	require.NoError(t, err)
	assert.Equal(t, "mine\n", string(body))

	require.NoError(t, g.syncFeatureFiles(vars, []scaffold.Feature{hostFeature}, []ManifestFeature{off("host")}))

	body, err = afero.ReadFile(fsys, "/p/internal/widgetkeys/keys.go")
	require.NoError(t, err)
	assert.Equal(t, "mine\n", string(body), "a rule keeps the file through a disable too")
}

func TestCommandOwner(t *testing.T) {
	t.Parallel()

	descriptions := []scaffold.Feature{hostFeature}

	for name, want := range map[string]string{"update": "update", "plugins": "host", "serve": ""} {
		owner, ok := commandOwnerIn(descriptions, name)
		assert.Equalf(t, want != "", ok, "%s", name)
		assert.Equalf(t, want, owner, "%s", name)
	}
}

// A feature's constant is declared in the root, so an external command's
// import alias steps clear of it as it does of the root's other names.
func TestDeclaredInRoot_HoldsTheFeaturesConstants(t *testing.T) {
	t.Parallel()

	g, _ := newFeatureFilesGenerator(t)
	declared := g.declaredInRoot([]scaffold.Spec{hostFeature.spec})

	assert.True(t, declared["hostKeySource"])

	ext := buildSkeletonExternalCommands([]ManifestExternalCommand{{
		Module: "example.com/x", Alias: "hostKeySource", Attach: []ManifestExternalAttach{{Constructor: "NewCmdX"}},
	}}, declared)
	assert.Equal(t, "hostKeySourcecmd", ext[0].PkgAlias)
}
