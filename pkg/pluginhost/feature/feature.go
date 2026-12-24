// Package feature describes the plugin host to the generator without linking
// it: importing it reaches neither the host nor its signing code (spec 0227
// D3), so gtb offers the host without becoming one.
package feature

import (
	_ "embed"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"
)

// ID is the plugin host feature.
const ID = props.PluginsCmd

// PreviewReason is why plugins are a preview, which doctor, version and the
// generator all say until the plugin transport's credentials are reviewed
// (spec 0223 D22, D69).
const PreviewReason = "the plugin transport's credentials are still under review"

// PackagePath is the package a project blank-imports to host plugins.
const PackagePath = "gitlab.com/phpboyscout/go-tool-base/pkg/pluginhost"

// Descriptor is the plugin host link, as pkg/pluginhost registers it and the
// generator reads it. On once linked, and opt-in, so a project hosts plugins
// only when its author asks (spec 0223 D9, spec 0227 D4).
var Descriptor = props.FeatureDescriptor{
	ID:           ID,
	ConstName:    "Feature",
	ConstPackage: PackagePath,
	Kind:         props.KindLink,
	Default:      true,
	OptIn:        true,
}

// The option names and their values.
const (
	OptionKeySource    = "key-source"
	OptionVerification = "verification"

	VerificationOn  = "on"
	VerificationOff = "off"
)

// TrustKeysDir is the trust-keys package's plugin key directory, relative to
// the project root. A partner's key and endorsement go in its partners/.
const TrustKeysDir = "internal/trustkeys/plugins"

// RevocationDir is the trust-keys package's plugin revocation directory,
// relative to the project root. gtb enable plugins writes the key that signs the
// tool's lists, the list, its signature and the keys-site URL into it (spec 0223
// D74, D75).
const RevocationDir = "internal/trustkeys/plugin-revocation"

// The revocation directory's files. The names match signing-trust's
// revocation files, which this package may not import (spec 0227 D3).
const (
	RevocationAuthorityFile = "authority.pub"
	RevocationListFile      = "revocations.json"
	RevocationSignatureFile = RevocationListFile + ".minisig"
	RevocationURLFile       = "url"
)

// The constants the generated root declares. Constants, so -ldflags -X cannot
// change them in a release pipeline (spec 0223 D68).
const (
	constUnverified = "pluginsUnverified"
	constKeySource  = "pluginKeySource"
)

//go:embed plugins.go.tmpl
var trustKeysPlugins string

//go:embed plugins_test.go.tmpl
var trustKeysPluginsTest string

// Feature is the plugin host as a scaffold.Feature.
type Feature struct{}

var _ scaffold.Feature = Feature{}

// Descriptor returns [Descriptor].
func (Feature) Descriptor() props.FeatureDescriptor { return Descriptor }

// Options are the key source (spec 0223 D56) and verification (D68). The
// plugin key and partners are files, not options (spec 0227 OQ2).
func (Feature) Options() []scaffold.Option {
	return []scaffold.Option{
		{
			Name:    OptionKeySource,
			Usage:   "where the plugin key comes from: embedded, external (its WKD copy) or both, which must match",
			Default: props.PluginKeySourceDefault,
			Choices: []string{props.PluginKeySourceDefault, "external", "both"},
		},
		{
			Name:    OptionVerification,
			Usage:   "whether the host checks who signed a plugin; off runs any plugin, and the tool says so wherever it can",
			Default: VerificationOn,
			Choices: []string{VerificationOn, VerificationOff},
		},
	}
}

// Spec is the host's commands, the trust-keys package's plugin key and
// revocation accessors and directories, the two constants, and the
// props.Tool.Plugins literal.
func (f Feature) Spec(values map[string]string) (scaffold.Spec, error) {
	if err := scaffold.CheckValues(f, values); err != nil {
		return scaffold.Spec{}, err
	}

	values = scaffold.WithDefaults(f, values)

	const trustKeys = "internal/trustkeys"

	return scaffold.Spec{
		Commands: []string{"plugin", "plugins"},
		Files: []scaffold.File{
			{Path: "internal/trustkeys/plugins.go", Body: trustKeysPlugins},
			{Path: "internal/trustkeys/plugins_test.go", Body: trustKeysPluginsTest},
			{Path: TrustKeysDir + "/.gitkeep"},
			{Path: TrustKeysDir + "/partners/.gitkeep"},
			{Path: RevocationDir + "/.gitkeep"},
		},
		Consts: []scaffold.Const{
			{
				Name:  constUnverified,
				Value: values[OptionVerification] == VerificationOff,
				Doc:   "pluginsUnverified is a host built to run plugins without checking who signed them.",
			},
			{
				Name:  constKeySource,
				Value: values[OptionKeySource],
				Doc:   "pluginKeySource is where the plugin key comes from: embedded, external or both.",
			},
		},
		ToolFields: []scaffold.ToolField{{
			Field: "Plugins",
			Type:  "PluginHostConfig",
			Values: []scaffold.FieldValue{
				{Name: "Unverified", Const: constUnverified},
				{Name: "KeySource", Const: constKeySource},
				{Name: "Keys", Call: &scaffold.Call{Package: trustKeys, Func: "PluginKeys"}},
				{Name: "Partners", Call: &scaffold.Call{Package: trustKeys, Func: "PluginPartners"}},
				{Name: "RevocationAuthority", Call: &scaffold.Call{Package: trustKeys, Func: "PluginRevocationAuthority"}},
				{Name: "RevocationList", Call: &scaffold.Call{Package: trustKeys, Func: "PluginRevocationList"}},
				{Name: "RevocationListSignature", Call: &scaffold.Call{Package: trustKeys, Func: "PluginRevocationListSignature"}},
				{Name: "RevocationListURL", Call: &scaffold.Call{Package: trustKeys, Func: "PluginRevocationListURL"}},
			},
		}},
	}, nil
}
