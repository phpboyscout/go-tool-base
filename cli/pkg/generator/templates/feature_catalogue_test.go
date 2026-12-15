package templates

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/features"

	mcpfeature "gitlab.com/phpboyscout/go-tool-base/pkg/mcp/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain"
	keychainfeature "gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain/feature"
)

// TestCatalogue_IsTheRegistryPlusTheDescriptions is spec 0199 T5 as spec 0227
// D5 amends it: every scaffoldable descriptor this binary declares, plus every
// feature the generator offers by description, appears exactly once with its
// ConstName and ConstPackage, and a declared feature's default agrees with
// what SetFeatures resolves.
func TestCatalogue_IsTheRegistryPlusTheDescriptions(t *testing.T) {
	t.Parallel()

	snapshot := features.Default().Snapshot()
	catalogue := Catalogue()

	seen := map[props.FeatureID]bool{}
	for _, d := range catalogue {
		assert.NotEmptyf(t, d.ConstName, "descriptor for %q needs a ConstName", d.ID)
		assert.NotEmptyf(t, d.ConstPackage, "descriptor for %q needs a ConstPackage", d.ID)
		assert.Falsef(t, seen[d.ID], "duplicate catalogue entry for %q", d.ID)
		seen[d.ID] = true
	}

	want := map[props.FeatureID]bool{}
	for _, k := range []props.FeatureKind{props.KindBuiltin, props.KindForge, props.KindLink} {
		for _, d := range snapshot.OfKind(k) {
			want[d.FeatureID()] = true
		}
	}

	for _, f := range Descriptions {
		want[f.Descriptor().ID] = true
	}

	assert.Len(t, catalogue, len(want), "the catalogue is every builtin, forge and link declared, plus the descriptions")
	for id := range want {
		assert.Truef(t, seen[id], "%q is declared or described but not in the catalogue", id)
	}

	defaults, err := features.Resolve(snapshot, props.StatesOf(props.SetFeatures()))
	require.NoError(t, err)

	for _, d := range catalogue {
		if _, declared := snapshot.Lookup(d.ID); declared {
			assert.Equalf(t, defaults.Enabled(d.ID), d.Default, "catalogue Default for %q disagrees with the registry", d.ID)
		}
	}
}

// TestCatalogueOf_OffersWhatIsNotLinked: a registry that links neither mcp nor
// the keychain still yields both, from their descriptions (spec 0227 D5).
func TestCatalogueOf_OffersWhatIsNotLinked(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	features.MustDeclare(r, props.FeatureDescriptor{ID: props.DocsCmd, ConstName: "DocsCmd", ConstPackage: "p", Kind: props.KindBuiltin, Default: true})

	ids := map[props.FeatureID]props.FeatureDescriptor{}
	for _, d := range CatalogueOf(r.Snapshot(), Descriptions) {
		ids[d.ID] = d
	}

	assert.Contains(t, ids, props.DocsCmd)
	assert.Equal(t, mcpfeature.Descriptor, ids[mcpfeature.ID])
	assert.Equal(t, keychainfeature.Descriptor, ids[keychainfeature.ID])
}

// TestCatalogue_LinksEveryScaffoldableFeature: the generator's catalogue is
// complete because this package links the forges and the keychain link. A
// forge or the keychain missing here would be a project the generator could
// not scaffold.
func TestCatalogue_LinksEveryScaffoldableFeature(t *testing.T) {
	t.Parallel()

	ids := map[props.FeatureID]props.FeatureKind{}
	for _, d := range Catalogue() {
		ids[d.ID] = d.Kind
	}

	for _, id := range []props.FeatureID{forge.GithubFeature, forge.GitlabFeature, forge.GiteaFeature, forge.CodebergFeature, forge.BitbucketFeature} {
		assert.Equalf(t, props.KindForge, ids[id], "%q must be a forge in the catalogue", id)
	}

	assert.Equal(t, props.KindLink, ids[keychain.KeychainFeature], "keychain is a link kind in the catalogue")

	d, ok := CatalogueEntry(string(keychain.KeychainFeature))
	require.True(t, ok)
	assert.Equal(t, "KeychainFeature", d.ConstName)
	assert.Equal(t, keychain.PackagePath, d.ConstPackage)
	assert.False(t, d.Default, "a link's presence is its enablement; the manifest entry decides")
}

// TestCatalogueIn_FollowsTheRegistryGiven: adding a descriptor to a registry
// adds a catalogue row; a plugin kind a downstream declares is not GTB's to
// scaffold and is filtered.
func TestCatalogueIn_FollowsTheRegistryGiven(t *testing.T) {
	t.Parallel()

	r := features.NewRegistry()
	require.NoError(t, r.Declare(props.FeatureDescriptor{ID: "extra", ConstName: "ExtraCmd", ConstPackage: "example.com/extra", Kind: props.KindBuiltin}))
	require.NoError(t, r.Declare(props.FeatureDescriptor{ID: "theirs", ConstName: "Theirs", ConstPackage: "example.com/theirs", Kind: "plugin"}))

	rows := CatalogueIn(r.Snapshot())
	require.Len(t, rows, 1)
	assert.Equal(t, props.FeatureID("extra"), rows[0].ID)

	_, ok := CatalogueEntry("nope")
	assert.False(t, ok)
}
