// Package feature describes the keychain link to the generator without
// linking it: importing it reaches no keychain backend (spec 0227 D3).
package feature

import (
	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// ID is the keychain feature.
const ID = props.FeatureID("keychain")

// PackagePath is the package a project blank-imports to link the keychain.
const PackagePath = "gitlab.com/phpboyscout/go-tool-base/pkg/setup/keychain"

// Descriptor is the keychain link, as pkg/setup/keychain registers it and the
// generator reads it. It declares no default: a project's manifest entry is
// what turns it on, and generation preselects it as a link.
var Descriptor = props.FeatureDescriptor{
	ID:           ID,
	ConstName:    "KeychainFeature",
	ConstPackage: PackagePath,
	Kind:         props.KindLink,
}

// Feature is the keychain link as a scaffold.Feature.
type Feature struct{}

var _ scaffold.Feature = Feature{}

// Descriptor returns [Descriptor].
func (Feature) Descriptor() props.FeatureDescriptor { return Descriptor }

// Options returns none: linking is the whole feature.
func (Feature) Options() []scaffold.Option { return nil }

// Spec is empty: the link file, written from the descriptor, is all it needs.
func (Feature) Spec(map[string]string) (scaffold.Spec, error) { return scaffold.Spec{}, nil }
