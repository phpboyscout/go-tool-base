package templates

import (
	"strings"
	"time"

	"gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/scaffold"

	"github.com/dave/jennifer/jen"
)

// SkeletonSubcommand describes a top-level command that must be registered in
// the generated NewCmdRoot function.
type SkeletonSubcommand struct {
	ImportPath  string // e.g. "github.com/org/repo/pkg/cmd/serve"
	PkgAlias    string // e.g. "serve"
	Constructor string // e.g. "NewCmdServe"
}

// SkeletonExternalCommand describes one external constructor (the declarative
// attachment channel) to render as an argument to NewCmdRoot. Args are injection
// tokens from the closed vocabulary ([ExternalArgTokens]); the template resolves
// each via [ExternalArgExpr]. When Wrap is true the constructor returns
// *cobra.Command and is wrapped in setup.Wrap("", …); otherwise it returns
// *setup.Command and is attached directly. Declarative attachments are un-gated,
// so the wrap label is always the empty string.
type SkeletonExternalCommand struct {
	ImportPath  string   // e.g. "example.com/release-tools"
	PkgAlias    string   // e.g. "releasetools"
	Constructor string   // e.g. "NewCmdPublish"
	Args        []string // injection tokens, e.g. ["logger"]
	Wrap        bool     // wrap in setup.Wrap("", …)
}

type SkeletonRootData struct {
	Name                  string
	Description           string
	ReleaseProvider       string
	ReleaseBaseURL        string // the static channel's base URL (spec 0203 D1)
	Host                  string
	Org                   string
	RepoName              string
	Private               bool
	DisabledFeatures      []string
	EnabledFeatures       []string
	HelpType              string // "slack", "teams", or ""
	SlackChannel          string
	SlackTeam             string
	TeamsChannel          string
	TeamsTeam             string
	TelemetryEndpoint     string
	TelemetryOTelEndpoint string
	EnvPrefix             string
	// ConfigLayers wires props.Tool.ConfigLayers in the generated root. Empty
	// means the project states nothing and inherits the framework default, so
	// no field is emitted — keeping generated output byte-identical for every
	// project that does not care.
	ConfigLayers []string
	// ConfigFormat is the tool's own config format; empty is YAML.
	ConfigFormat string
	// ConfigKeyCase is the config stack's key mode. Only "exact" emits a
	// field: folded is the default, so a folded root renders as before.
	ConfigKeyCase string
	// ConfigDir is the user directory's style. Only "xdg" emits a field, since
	// the empty value is home (spec 0221).
	ConfigDir string
	// ConfigFileOnly are the keys no prefixed environment variable may set (spec 0214).
	ConfigFileOnly []string
	// ConfigNotFromProject are the keys no project-local config file may set (spec 0231).
	ConfigNotFromProject []string
	// ConfigSources are the declared config source slots (spec 0204 D15).
	ConfigSources []ConfigSourceData
	// UpdatePolicy wires props.Tool.UpdatePolicy in the generated root. Empty
	// (or "disabled") leaves the field off so the framework default applies;
	// "prompt"/"enabled" emit the matching props.UpdatePolicy* constant.
	UpdatePolicy string
	// UpdateCheckInterval wires props.Tool.UpdateCheckInterval as a Go duration
	// string (e.g. "24h"). Empty, unparseable, or non-positive values leave the
	// field off so the framework default (24h) applies.
	UpdateCheckInterval string
	// MCPWithhold wires props.Tool.MCP.Withhold (spec 0213).
	MCPWithhold []string
	// MCPEnable wires props.Tool.MCP.Enable (spec 0232).
	MCPEnable []string
	// SigningEnabled gates the Signing: props.SigningConfig{...} block.
	// When true the generated tool wires trustkeys.Keys() and
	// trustkeys.AuthorityKeys() as its embedded trust anchors; ModulePath
	// supplies the import path for that package.
	SigningEnabled bool
	// RotationAuthority keeps the RotationAuthorityKeys line of a project that
	// already holds a release-rotation key.
	RotationAuthority bool
	ModulePath        string
	// AutoInitialise wires props.Tool.Bootstrap.AutoInitialise. When true the
	// generated tool auto-runs a non-interactive init if config is missing.
	AutoInitialise bool
	// SkipConfigCheck wires props.Tool.Bootstrap.SkipConfigCheck — commands
	// (by Name() or full CommandPath()) whose missing-config gate is relaxed.
	SkipConfigCheck []string
	// AuxiliaryCommands wires props.Tool.Bootstrap.AuxiliaryCommands, the
	// commands that take the root pre-run's fast path (spec 0197 D4).
	AuxiliaryCommands []string
	// RequireChecksum wires props.Tool.Signing.RequireChecksum when the author
	// set it; false leaves the framework default (spec 0197 D4).
	RequireChecksum bool
	// RequireSignature, KeySource, RequireExternalCrosscheck and
	// ExternalKeyEmail wire the signing baseline on props.Tool.Signing when
	// signing is enabled; a zero value leaves the framework default (spec 0225).
	RequireSignature          bool
	KeySource                 string
	RequireExternalCrosscheck bool
	ExternalKeyEmail          string
	Subcommands               []SkeletonSubcommand
	// ExternalCommands are declarative external-module attachments rendered as
	// additional NewCmdRoot arguments (see the external-command-attachment spec).
	ExternalCommands []SkeletonExternalCommand
	// ExternalAdapter, when true, spreads external.Commands(p) — the user-owned
	// adapter escape hatch at <ModulePath>/pkg/cmd/external — into NewCmdRoot.
	ExternalAdapter bool
	// Scaffolds are the specs of the enabled features that describe their own
	// scaffold (spec 0227): their constants and props.Tool fields.
	Scaffolds []scaffold.Spec
}

func SkeletonRoot(data SkeletonRootData) *jen.File {
	f := jen.NewFile("root")
	f.HeaderComment("Code generated by gtb. DO NOT EDIT.")

	f.Comment("//go:embed assets/*")
	f.Var().Id("assets").Qual("embed", "FS")

	// When telemetry is configured, emit the otelAuth var and init() override.
	if data.TelemetryEndpoint != "" || data.TelemetryOTelEndpoint != "" {
		f.Comment("otelAuth is injected at compile time via ldflags as a pre-encoded")
		f.Comment("base64(\"<user>:<token>\") string for the OTLP Basic auth header.")
		f.Comment("For local development, set OTEL_API_KEY to the raw \"<user>:<token>\"")
		f.Comment("credential; init() base64-encodes it so the header stays RFC 7617-valid.")
		f.Comment("")
		f.Comment("nolint:gochecknoglobals // compile-time injection requires package-level var")
		f.Var().Id("otelAuth").String()

		f.Func().Id("init").Params().Block(
			jen.If(
				jen.Id("raw").Op(":=").Qual("os", "Getenv").Call(jen.Lit("OTEL_API_KEY")),
				jen.Id("raw").Op("!=").Lit(""),
			).Block(
				jen.Id("otelAuth").Op("=").Qual("encoding/base64", "StdEncoding").Dot("EncodeToString").Call(
					jen.Index().Byte().Parens(jen.Id("raw")),
				),
			),
		)
	}

	f.ImportAlias("gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root", "gtbRoot")

	addScaffoldConsts(f, data.Scaffolds)

	rootCmdInit := buildRootCmdInit(f, data)

	toolDict := buildToolDict(data)

	f.Comment("NewCmdRoot builds the tool's Props through props.New, the one construction")
	f.Comment("path, and the command tree on it. The error is a wiring defect in this")
	f.Comment("file (an unnamed tool, a feature enabled that no import declares); main")
	f.Comment("exits 2 on it.")
	f.Func().Id("NewCmdRoot").Params(
		jen.Id("v").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/version", "Info"),
	).Params(
		jen.Op("*").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/setup", "Command"),
		jen.Op("*").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "Props"),
		jen.Error(),
	).Block(
		jen.Id("l").Op(":=").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/logger", "NewCharm").Call(
			jen.Qual("os", "Stderr"),
			jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/logger", "WithTimestamp").Call(jen.True()),
			jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/logger", "WithLevel").Call(
				jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/logger", "InfoLevel"),
			),
		),
		jen.Line(),
		jen.Id("tool").Op(":=").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "Tool").Values(toolDict),
		jen.Line(),
		jen.List(jen.Id("p"), jen.Id("err")).Op(":=").Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "New").Call(
			jen.Id("tool"),
			jen.Id("l"),
			jen.Qual("github.com/spf13/afero", "NewOsFs").Call(),
			jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "WithAssets").Call(
				jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "NewAssets").Call(jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "AssetMap").Values(jen.Dict{jen.Lit("root"): jen.Op("&").Id("assets")})),
			),
			jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "WithVersion").Call(jen.Id("v")),
		),
		jen.If(jen.Id("err").Op("!=").Nil()).Block(
			jen.Return(jen.Nil(), jen.Nil(), jen.Id("err")),
		),
		jen.Line(),
		rootCmdInit,
		jen.Line(),
		jen.Return(jen.Id("rootCmd"), jen.Id("p"), jen.Nil()),
	)

	return f
}

const (
	gtbRootPath  = "gitlab.com/phpboyscout/go-tool-base/pkg/cmd/root"
	gtbSetupPath = "gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// buildRootCmdInit renders the `rootCmd := gtbRoot.NewCmdRoot(p, …)` statement,
// wiring local subcommands and the two external-attachment channels.
//
// Local subcommands and declarative external attachments are rendered as
// individual *setup.Command arguments. The adapter channel (external.Commands(p))
// returns a slice, and Go forbids mixing individual args with a spread in one
// call, so when the adapter is present the arguments are assembled with
// append([]*setup.Command{…}, external.Commands(p)...) and spread. When there is
// no adapter the simpler inline form is used, so a project with neither an
// adapter nor declarative attachments renders byte-identically to before.
func buildRootCmdInit(f *jen.File, data SkeletonRootData) *jen.Statement {
	subExprs := make([]jen.Code, 0, len(data.Subcommands)+len(data.ExternalCommands))

	for _, sub := range data.Subcommands {
		f.ImportAlias(sub.ImportPath, sub.PkgAlias)
		subExprs = append(subExprs, jen.Qual(sub.ImportPath, sub.Constructor).Call(jen.Id("p")))
	}

	for _, ext := range data.ExternalCommands {
		f.ImportAlias(ext.ImportPath, ext.PkgAlias)

		argExprs := make([]jen.Code, 0, len(ext.Args))
		for _, tok := range ext.Args {
			argExprs = append(argExprs, ExternalArgExpr(tok))
		}

		call := jen.Qual(ext.ImportPath, ext.Constructor).Call(argExprs...)
		if ext.Wrap {
			call = jen.Qual(gtbSetupPath, "Wrap").Call(jen.Lit(""), call)
		}

		subExprs = append(subExprs, call)
	}

	newCmdRoot := jen.Qual(gtbRootPath, "NewCmdRoot")

	if !data.ExternalAdapter {
		args := append([]jen.Code{jen.Id("p")}, subExprs...)

		return jen.Id("rootCmd").Op(":=").Add(newCmdRoot).Call(args...)
	}

	adapterImport := data.ModulePath + "/pkg/cmd/external"
	f.ImportAlias(adapterImport, "external")

	subSlice := jen.Index().Op("*").Qual(gtbSetupPath, "Command").Values(subExprs...)
	adapterSpread := jen.Qual(adapterImport, "Commands").Call(jen.Id("p")).Op("...")
	allArgs := jen.Append(subSlice, adapterSpread).Op("...")

	return jen.Id("rootCmd").Op(":=").Add(newCmdRoot).Call(jen.Id("p"), allArgs)
}

func buildToolDict(data SkeletonRootData) jen.Dict {
	toolDict := jen.Dict{
		jen.Id("Name"):          jen.Lit(data.Name),
		jen.Id("Summary"):       jen.Lit(data.Name + " utility"),
		jen.Id("Description"):   jen.Lit(data.Description),
		jen.Id("ReleaseSource"): jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ReleaseSource").Values(buildReleaseSourceDict(data)),
	}

	if data.EnvPrefix != "" {
		toolDict[jen.Id("EnvPrefix")] = jen.Lit(data.EnvPrefix)
	}

	// Only a stated layer set emits a field. An unstated one resolves to the
	// framework default at runtime, so emitting it would add noise that says
	// nothing — and would change existing generated output.
	if spec := buildConfigSpec(data); spec != nil {
		toolDict[jen.Id("Config")] = spec
	}

	// Wire a non-default update policy. "disabled" is the framework default, so
	// only "prompt"/"enabled" emit a field (keeps the generated Tool minimal).
	if c := updatePolicyConst(data.UpdatePolicy); c != "" {
		toolDict[jen.Id("UpdatePolicy")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", c)
	}

	// Wire a non-default check interval. Empty/zero means "framework default"
	// (24h), so only a positive duration emits a field.
	if code, ok := updateCheckIntervalCode(data.UpdateCheckInterval); ok {
		toolDict[jen.Id("UpdateCheckInterval")] = code
	}

	toolFieldLitsFor(data).emit(toolDict)

	switch data.HelpType {
	case "slack":
		toolDict[jen.Id("Help")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "SlackHelp").Values(jen.Dict{
			jen.Id("Channel"): jen.Lit(data.SlackChannel),
			jen.Id("Team"):    jen.Lit(data.SlackTeam),
		})
	case "teams":
		toolDict[jen.Id("Help")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "TeamsHelp").Values(jen.Dict{
			jen.Id("Channel"): jen.Lit(data.TeamsChannel),
			jen.Id("Team"):    jen.Lit(data.TeamsTeam),
		})
	}

	if len(data.DisabledFeatures) > 0 || len(data.EnabledFeatures) > 0 {
		toolDict[jen.Id("Features")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "SetFeatures").Call(buildFeatures(data)...)
	}

	applyOptionalToolConfig(toolDict, data)

	return toolDict
}

// applyOptionalToolConfig adds the Telemetry and Signing entries to the
// tool dict when their manifest values are present. Extracted from
// buildToolDict to keep that function's cyclomatic complexity in check.
// updatePolicyConst maps a manifest update-policy value to the matching
// props.UpdatePolicy* constant name, or "" for the framework default
// (empty/"disabled") so no field is emitted. Validation upstream rejects any
// other value before render.
func updatePolicyConst(policy string) string {
	switch policy {
	case "prompt":
		return "UpdatePolicyPrompt"
	case "enabled":
		return "UpdatePolicyEnabled"
	default:
		return ""
	}
}

// updateCheckIntervalCode renders a Go duration string (e.g. "24h") as a
// readable time.Duration expression for the generated Tool literal — choosing
// the largest whole unit (`168 * time.Hour`, `30 * time.Minute`) and falling
// back to a raw time.Duration nanosecond literal for sub-second remainders.
// It returns ok=false for empty, unparseable, or non-positive values so the
// caller omits the field and the framework default (24h) applies. Validation
// upstream rejects malformed values before render; the parse guard here is
// defence-in-depth.
func updateCheckIntervalCode(raw string) (jen.Code, bool) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return nil, false
	}

	switch {
	case d%time.Hour == 0:
		return jen.Lit(int(d/time.Hour)).Op("*").Qual("time", "Hour"), true
	case d%time.Minute == 0:
		return jen.Lit(int(d/time.Minute)).Op("*").Qual("time", "Minute"), true
	case d%time.Second == 0:
		return jen.Lit(int(d/time.Second)).Op("*").Qual("time", "Second"), true
	case d%time.Millisecond == 0:
		return jen.Lit(int(d/time.Millisecond)).Op("*").Qual("time", "Millisecond"), true
	default:
		return jen.Qual("time", "Duration").Call(jen.Lit(int(d))), true
	}
}

func applyOptionalToolConfig(toolDict jen.Dict, data SkeletonRootData) {
	if telemetry, ok := telemetryConfigValue(data); ok {
		toolDict[jen.Id("Telemetry")] = telemetry
	}

	// When signing is enabled, wire the embedded trust anchor from the
	// generated internal/trustkeys package; a required checksum is the
	// author's baseline on the same SigningConfig (spec 0197 D4). Like
	// Telemetry, a conditional dict entry driven entirely from manifest values.
	if signing, ok := signingConfigValue(data); ok {
		toolDict[jen.Id("Signing")] = signing
	}

	// Bootstrap policy: emit a props.BootstrapPolicy{...} literal only when a
	// non-default value is set, keeping the generated Tool minimal.
	if bootstrap, ok := bootstrapPolicyValue(data); ok {
		toolDict[jen.Id("Bootstrap")] = bootstrap
	}
}

func signingConfigValue(data SkeletonRootData) (jen.Code, bool) {
	signingDict := jen.Dict{}

	if data.SigningEnabled && data.ModulePath != "" {
		signingDict[jen.Id("EmbeddedKeys")] = jen.Qual(data.ModulePath+"/internal/trustkeys", "Keys").Call()
		signingDict[jen.Id("AnchorOnlyKeys")] = jen.Qual(data.ModulePath+"/internal/trustkeys", "AuthorityKeys").Call()

		if data.RotationAuthority {
			signingDict[jen.Id("RotationAuthorityKeys")] = jen.Qual(data.ModulePath+"/internal/trustkeys", "RotationAuthorityKeys").Call()
		}
	}

	if data.RequireChecksum {
		signingDict[jen.Id("RequireChecksum")] = boolPtrTrue()
	}

	if data.SigningEnabled {
		addSigningPosture(signingDict, data)
	}

	if len(signingDict) == 0 {
		return nil, false
	}

	return jen.Qual(propsPkg, "SigningConfig").Values(signingDict), true
}

func boolPtrTrue() *jen.Statement { return jen.Qual(propsPkg, "BoolPtr").Call(jen.True()) }

func addSigningPosture(signingDict jen.Dict, data SkeletonRootData) {
	if data.RequireSignature {
		signingDict[jen.Id("RequireSignature")] = boolPtrTrue()
	}

	if data.KeySource != "" && data.KeySource != props.KeySourceDefault {
		signingDict[jen.Id("KeySource")] = jen.Lit(data.KeySource)
	}

	if data.RequireExternalCrosscheck {
		signingDict[jen.Id("RequireExternalCrosscheck")] = boolPtrTrue()
	}

	if data.ExternalKeyEmail != "" {
		signingDict[jen.Id("ExternalKeyEmail")] = jen.Lit(data.ExternalKeyEmail)
	}
}

func stringSliceLit(values []string) jen.Code {
	entries := make([]jen.Code, 0, len(values))
	for _, v := range values {
		entries = append(entries, jen.Lit(v))
	}

	return jen.Index().String().Values(entries...)
}

// bootstrapPolicyValue builds the props.BootstrapPolicy value from the manifest
// bootstrap settings, reporting whether any were set (so the caller omits the
// field when both are zero).
func bootstrapPolicyValue(data SkeletonRootData) (jen.Code, bool) {
	bootstrapDict := jen.Dict{}

	if data.AutoInitialise {
		bootstrapDict[jen.Id("AutoInitialise")] = jen.True()
	}

	if len(data.SkipConfigCheck) > 0 {
		bootstrapDict[jen.Id("SkipConfigCheck")] = stringSliceLit(data.SkipConfigCheck)
	}

	if len(data.AuxiliaryCommands) > 0 {
		bootstrapDict[jen.Id("AuxiliaryCommands")] = stringSliceLit(data.AuxiliaryCommands)
	}

	if len(bootstrapDict) == 0 {
		return nil, false
	}

	return jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "BootstrapPolicy").Values(bootstrapDict), true
}

// telemetryConfigValue builds the props.TelemetryConfig value from the
// manifest telemetry settings, reporting whether any were set. OTel takes
// precedence over the plain endpoint.
func telemetryConfigValue(data SkeletonRootData) (jen.Code, bool) {
	telemetryDict := jen.Dict{}

	switch {
	case data.TelemetryOTelEndpoint != "":
		telemetryDict[jen.Id("OTelEndpoint")] = jen.Lit(data.TelemetryOTelEndpoint)
		telemetryDict[jen.Id("OTelHeaders")] = jen.Map(jen.String()).String().Values(jen.Dict{
			jen.Lit("Authorization"): jen.Lit("Basic ").Op("+").Id("otelAuth"),
		})
	case data.TelemetryEndpoint != "":
		telemetryDict[jen.Id("Endpoint")] = jen.Lit(data.TelemetryEndpoint)
	default:
		return nil, false
	}

	return jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "TelemetryConfig").Values(telemetryDict), true
}

// buildReleaseSourceDict is the tool's props.ReleaseSource. On the static
// channel it is the type and the base URL and nothing else (spec 0203 D7):
// the reader is part of the framework and consults no forge.
func buildReleaseSourceDict(data SkeletonRootData) jen.Dict {
	if data.ReleaseProvider == "static" {
		return jen.Dict{
			jen.Id("Type"):    jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ReleaseSourceStatic"),
			jen.Id("BaseURL"): jen.Lit(data.ReleaseBaseURL),
		}
	}

	d := jen.Dict{
		jen.Id("Type"):  jen.Lit(data.ReleaseProvider),
		jen.Id("Host"):  jen.Lit(data.Host),
		jen.Id("Owner"): jen.Lit(data.Org),
		jen.Id("Repo"):  jen.Lit(data.RepoName),
	}

	if data.Private {
		d[jen.Id("Private")] = jen.True()
	}

	return d
}

// buildConfigSpec renders props.Tool.Config, or nil when the tool states
// neither a layer set nor an own format.
func buildConfigSpec(data SkeletonRootData) jen.Code {
	spec := jen.Dict{}

	if len(data.ConfigLayers) > 0 {
		spec[jen.Id("Layers")] = buildConfigLayers(data.ConfigLayers)
	}

	if data.ConfigFormat != "" {
		spec[jen.Id("Format")] = jen.Lit(data.ConfigFormat)
	}

	if len(data.ConfigSources) > 0 {
		spec[jen.Id("Sources")] = buildConfigSources(data.ConfigSources)
	}

	if data.ConfigDir == "xdg" {
		spec[jen.Id("Dir")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ConfigDirXDG")
	}

	if data.ConfigKeyCase == "exact" {
		spec[jen.Id("KeyCase")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "KeyCaseExact")
	}

	if len(data.ConfigFileOnly) > 0 {
		spec[jen.Id("FileOnly")] = stringSliceLit(data.ConfigFileOnly)
	}

	if len(data.ConfigNotFromProject) > 0 {
		spec[jen.Id("NotFromProject")] = stringSliceLit(data.ConfigNotFromProject)
	}

	if len(spec) == 0 {
		return nil
	}

	return jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ConfigSpec").Values(spec)
}

// ConfigSourceData is one declared config source slot as the root renders
// it.
type ConfigSourceData struct {
	Name     string
	Kind     string
	Required *bool
	Writable *bool
}

// buildConfigSources renders the declared slots as props.ConfigSource
// literals, stating required and writable only when the manifest does.
func buildConfigSources(sources []ConfigSourceData) jen.Code {
	items := make([]jen.Code, 0, len(sources))

	for _, s := range sources {
		fields := jen.Dict{jen.Id("Name"): jen.Lit(s.Name), jen.Id("Kind"): jen.Lit(s.Kind)}

		if s.Required != nil {
			fields[jen.Id("Required")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "BoolPtr").Call(jen.Lit(*s.Required))
		}

		if s.Writable != nil {
			fields[jen.Id("Writable")] = jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "BoolPtr").Call(jen.Lit(*s.Writable))
		}

		items = append(items, jen.Values(fields))
	}

	return jen.Index().Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ConfigSource").Values(items...)
}

// buildConfigLayers renders the declared layer set as props.ConfigLayer
// constants rather than string literals, so a layer name that no longer exists
// fails the generated project's build instead of silently resolving to nothing
// at runtime.
func buildConfigLayers(layers []string) jen.Code {
	items := make([]jen.Code, 0, len(layers))

	for _, l := range layers {
		// A built-in layer is its constant, so a renamed one fails the
		// build; a source's layer is its slot name (spec 0204 D15).
		if !props.IsValidConfigLayer(props.ConfigLayer(l)) {
			items = append(items, jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ConfigLayer").Call(jen.Lit(l)))

			continue
		}

		items = append(items,
			jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", ConfigLayerConstName(l)))
	}

	return jen.Index().Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "ConfigLayer").Values(items...)
}

// ConfigLayerConstName maps a manifest layer name to its exported props
// constant. Exported so the mapping can be asserted directly rather than only
// through rendered output.
func ConfigLayerConstName(name string) string {
	return "Layer" + strings.ToUpper(name[:1]) + name[1:]
}

func buildFeatures(data SkeletonRootData) []jen.Code {
	items := []jen.Code{}

	for _, f := range data.DisabledFeatures {
		if cmd := getFeatureCmd(f); cmd != nil {
			items = append(items, jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "Disable").Call(cmd))
		}
	}

	for _, f := range data.EnabledFeatures {
		if cmd := getFeatureCmd(f); cmd != nil {
			items = append(items, jen.Qual("gitlab.com/phpboyscout/go-tool-base/pkg/props", "Enable").Call(cmd))
		}
	}

	return items
}

// getFeatureCmd maps a feature config name to the jen expression naming its
// FeatureID constant, derived from the catalogue shared with the manifest
// scanner, so the renderer and scanner cannot disagree about the constant
// token for a feature. Returns nil for an unknown name and for a link kind
// (keychain), which is toggled by its file, not by SetFeatures.
//
// The qualifier comes from the descriptor rather than being hard-coded to
// props: forge features declare their constants in pkg/setup/forge, and
// assuming props emitted an identifier that does not exist there. jennifer adds
// whichever import the qualifier needs.
func getFeatureCmd(feature string) jen.Code {
	d, ok := CatalogueEntry(feature)
	if !ok || d.Kind == props.KindLink {
		return nil
	}

	return jen.Qual(d.ConstPackage, d.ConstName)
}
