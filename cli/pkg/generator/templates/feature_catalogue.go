package templates

import (
	"gitlab.com/phpboyscout/go/features"

	mcpfeature "gitlab.com/phpboyscout/go-tool-base/pkg/mcp/feature"
	pluginfeature "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost/feature"
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
	keychainfeature "gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain/feature"

	// The forges are offered by linking them. A downstream tool's own
	// registrations are not GTB's to scaffold and are filtered by kind (spec
	// 0184 D6, spec 0199 D6).
	_ "gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
)

// Descriptions are the features the generator offers without linking them
// (spec 0227 D5).
var Descriptions = []scaffold.Feature{
	mcpfeature.Feature{},
	keychainfeature.Feature{},
	pluginfeature.Feature{},
}

// scaffoldableKinds are the kinds a generated project may select. Everything
// the framework offers a tool is one of these; a plugin kind registered by a
// downstream is that downstream's business.
var scaffoldableKinds = []props.FeatureKind{props.KindBuiltin, props.KindForge, props.KindLink}

// Catalogue is the ordered name<->constant<->default table for every
// scaffoldable feature, derived from the feature registry rather than written
// out (spec 0199 D6). The SetFeatures renderer, the manifest scanner, the
// feature toggles and the forge chooser all read it, so the mapping has one
// origin. The order is the snapshot's: built-ins as their constant block
// declares them, then the rest by kind and ID.
//
// It was a hand-written table until the registry stopped sealing on read:
// deriving it at package init would have made every later RegisterFeature
// panic. A snapshot is safe to take at any time.
func Catalogue() []props.FeatureDescriptor {
	return CatalogueOf(features.Default().Snapshot(), Descriptions)
}

// CatalogueOf is the catalogue of e plus every description, by feature ID. A
// description's descriptor wins where e holds the same ID; the link package
// registers that same value, so they agree. Declaring both into a fresh
// registry keeps the order the registry gives. A refused entry is left out and
// recorded with [props.RefuseStart].
func CatalogueOf(e props.Enumerator, descriptions []scaffold.Feature) []props.FeatureDescriptor {
	described := make(map[props.FeatureID]bool, len(descriptions))
	fresh := features.NewRegistry()

	for _, f := range descriptions {
		d := f.Descriptor()
		described[d.ID] = true
		props.RefuseStart(fresh.Declare(d))
	}

	for _, d := range props.DescriptorsIn(e) {
		if !described[d.ID] {
			props.RefuseStart(fresh.Declare(d))
		}
	}

	return CatalogueIn(fresh.Snapshot())
}

// DescriptionOf returns the description of the feature named id, if the
// generator has one.
func DescriptionOf(id props.FeatureID) (scaffold.Feature, bool) {
	for _, f := range Descriptions {
		if f.Descriptor().ID == id {
			return f, true
		}
	}

	return nil, false
}

// CatalogueIn is Catalogue over an enumeration of the caller's choosing.
func CatalogueIn(e props.Enumerator) []props.FeatureDescriptor {
	var out []props.FeatureDescriptor

	for _, d := range props.DescriptorsIn(e) {
		for _, k := range scaffoldableKinds {
			if d.Kind == k {
				out = append(out, d)

				break
			}
		}
	}

	return out
}

// CatalogueEntry returns the catalogue row for name, if it is scaffoldable.
func CatalogueEntry(name string) (props.FeatureDescriptor, bool) {
	for _, d := range Catalogue() {
		if string(d.ID) == name {
			return d, true
		}
	}

	return props.FeatureDescriptor{}, false
}
