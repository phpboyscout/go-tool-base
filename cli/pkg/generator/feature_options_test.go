package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

func direct() map[string]string { return map[string]string{"mode": "direct"} }

func TestSetFeatureOption(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		before []ManifestFeature
		value  string
		want   []ManifestFeature
	}{
		{
			name:  "creates the entry mcp has none for",
			value: "direct",
			want:  []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}},
		},
		{
			name:   "keeps a disabled feature disabled",
			before: []ManifestFeature{{Name: "mcp"}},
			value:  "direct",
			want:   []ManifestFeature{{Name: "mcp", Options: direct()}},
		},
		{
			name:   "setting the default removes the key and the entry",
			before: []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}},
			value:  "compact",
			want:   []ManifestFeature{},
		},
		{
			name:   "a disabled entry stays once its options go",
			before: []ManifestFeature{{Name: "mcp", Options: direct()}},
			value:  "compact",
			want:   []ManifestFeature{{Name: "mcp"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := setFeatureOption(tt.before, "mcp", "mode", tt.value)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSetFeatureOption_Refuses(t *testing.T) {
	t.Parallel()

	_, err := setFeatureOption(nil, "mcp", "mode", "chatty")
	require.ErrorIs(t, err, scaffold.ErrBadValue)

	_, err = setFeatureOption(nil, "mcp", "volume", "11")
	require.ErrorIs(t, err, scaffold.ErrUnknownOption)

	_, err = setFeatureOption(nil, "docs", "mode", "x")
	require.ErrorIs(t, err, ErrNoFeatureOptions)
}

func TestUnsetFeatureOption(t *testing.T) {
	t.Parallel()

	got, err := unsetFeatureOption([]ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}, "mcp", "mode")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestFeatureOptionValue_IsStoredOrDefault(t *testing.T) {
	t.Parallel()

	v, err := featureOptionValue(nil, "mcp", "mode")
	require.NoError(t, err)
	assert.Equal(t, "compact", v)

	v, err = featureOptionValue([]ManifestFeature{{Name: "mcp", Options: direct()}}, "mcp", "mode")
	require.NoError(t, err)
	assert.Equal(t, "direct", v)
}

// The toggles and normalisation carry options across: disabling a feature
// keeps them, and an entry with options survives at its default state.
func TestOptionsSurviveTogglesAndNormalising(t *testing.T) {
	t.Parallel()

	features := []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}

	off, changed := applyFeatureChanges(features, map[string]bool{"mcp": false})
	assert.Equal(t, []string{"mcp"}, changed)
	assert.Equal(t, []ManifestFeature{{Name: "mcp", Options: direct()}}, off)

	on, _ := applyFeatureChanges(off, map[string]bool{"mcp": true})
	assert.Equal(t, []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}, on)

	assert.Equal(t, features, normaliseManifestFeatures(features))
	assert.Empty(t, normaliseManifestFeatures([]ManifestFeature{{Name: "mcp", Enabled: true, Options: map[string]string{"mode": "compact"}}}),
		"an option at its default is dropped, and then so is the entry")
}

func TestValidateFeatureOptions(t *testing.T) {
	t.Parallel()

	require.NoError(t, validateFeatureOptions([]ManifestFeature{{Name: "mcp", Options: direct()}}))
	require.ErrorIs(t, validateFeatureOptions([]ManifestFeature{{Name: "mcp", Options: map[string]string{"mode": "x"}}}), scaffold.ErrBadValue)
	require.ErrorIs(t, validateFeatureOptions([]ManifestFeature{{Name: "docs", Options: map[string]string{"a": "b"}}}), ErrNoFeatureOptions)
}

func TestFeatureSpecs_RenderTheStoredOptions(t *testing.T) {
	t.Parallel()

	specs, err := featureSpecs(nil, nil)
	require.NoError(t, err)
	assert.Empty(t, specs)

	mcp, ok := describedFeature("mcp")
	require.True(t, ok)

	specs, err = featureSpecs([]scaffold.Feature{mcp}, []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}})
	require.NoError(t, err)
	require.Len(t, specs, 1)
	assert.Len(t, specs[0].ToolFields, 1)
}

func TestParseFeatureOption(t *testing.T) {
	t.Parallel()

	f, o, v, err := ParseFeatureOption("mcp.mode=direct")
	require.NoError(t, err)
	assert.Equal(t, []string{"mcp", "mode", "direct"}, []string{f, o, v})

	for _, bad := range []string{"mcp.mode", "mode=direct", ".mode=direct", "mcp.=direct", "mcp.mode="} {
		_, _, _, err := ParseFeatureOption(bad)
		require.ErrorIs(t, err, ErrInvalidInput, bad)
	}
}

func TestApplyFeatureOptions(t *testing.T) {
	t.Parallel()

	features := []ManifestFeature{{Name: "mcp", Enabled: true}, {Name: "docs"}}

	got := ApplyFeatureOptions(features, map[string]map[string]string{"mcp": direct()})
	assert.Equal(t, []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}, {Name: "docs"}}, got)
	assert.Nil(t, features[0].Options, "the input is not changed")

	got = ApplyFeatureOptions(nil, map[string]map[string]string{"mcp": direct()})
	assert.Equal(t, []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}, got,
		"a feature not in the list gets an entry at its default state")

	assert.Equal(t, map[string]map[string]string{"mcp": direct()}, FeatureOptionsOf(got))
	assert.Empty(t, FeatureOptionsOf(features))
}

func TestCheckRequestedFeatureOptions(t *testing.T) {
	t.Parallel()

	on := []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}
	require.NoError(t, CheckRequestedFeatureOptions(on))

	off := []ManifestFeature{{Name: "mcp", Options: direct()}}
	require.ErrorIs(t, CheckRequestedFeatureOptions(off), ErrInvalidInput, "an option for a feature the run leaves off")

	bad := []ManifestFeature{{Name: "mcp", Enabled: true, Options: map[string]string{"mode": "x"}}}
	require.ErrorIs(t, CheckRequestedFeatureOptions(bad), scaffold.ErrBadValue)
}

func TestDiffAuthorSettings_ListsOptionChanges(t *testing.T) {
	t.Parallel()

	before := &Manifest{}
	after := &Manifest{Properties: ManifestProperties{Features: []ManifestFeature{{Name: "mcp", Enabled: true, Options: direct()}}}}

	assert.Equal(t, []string{"features.mcp.mode: compact -> direct"}, DiffAuthorSettings(before, after))
	assert.Empty(t, DiffAuthorSettings(after, after))
}

func TestOptionsOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "mode", OptionsOf("mcp")[0].Name)
	assert.Empty(t, OptionsOf("docs"))
}

func TestOptionedFeatures(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"mcp", "plugins"}, OptionedFeatures(), "the keychain takes no options")
}
