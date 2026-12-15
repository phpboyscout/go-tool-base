package generator

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
)

// The catalogue every opt-in test reads: one of each shape the generator meets
// (spec 0227 D4).
var optInCatalogue = []props.FeatureDescriptor{
	{ID: "docs", Kind: props.KindBuiltin, Default: true},
	{ID: "ai", Kind: props.KindBuiltin},
	{ID: "mcp", Kind: props.KindLink, Default: true, ConstPackage: "example.com/mcp"},
	{ID: "keychain", Kind: props.KindLink, ConstPackage: "example.com/keychain"},
	{ID: "plugins", Kind: props.KindLink, Default: true, OptIn: true, ConstPackage: "example.com/pluginhost"},
	{ID: "github", Kind: props.KindForge},
}

func TestDefaultSelectedIn_LeavesOptInOut(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"docs", "mcp", "keychain"}, defaultSelectedIn(optInCatalogue))
}

func TestDefaultEnabledIn_OptInIsOffWhenSilent(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]bool{
		"docs": true, "ai": false, "mcp": true, "keychain": false, "plugins": false, "github": false, "unknown": false,
	} {
		assert.Equal(t, want, defaultEnabledIn(optInCatalogue, name), name)
	}
}

func TestLinkDeltas(t *testing.T) {
	t.Parallel()

	links := []props.FeatureDescriptor{optInCatalogue[2], optInCatalogue[3], optInCatalogue[4]}

	tests := []struct {
		name    string
		present map[props.FeatureID]bool
		want    []ManifestFeature
	}{
		{
			name:    "the default project records nothing",
			present: map[props.FeatureID]bool{"mcp": true},
			want:    nil,
		},
		{
			name:    "an opt-in link present is recorded as on",
			present: map[props.FeatureID]bool{"mcp": true, "plugins": true},
			want:    []ManifestFeature{{Name: "plugins", Enabled: true}},
		},
		{
			name:    "keychain present and mcp absent are recorded",
			present: map[props.FeatureID]bool{"keychain": true},
			want:    []ManifestFeature{{Name: "mcp", Enabled: false}, {Name: "keychain", Enabled: true}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := linkDeltas(nil, links, func(d props.FeatureDescriptor) bool { return tt.present[d.ID] })
			assert.Equal(t, tt.want, got)
		})
	}
}
