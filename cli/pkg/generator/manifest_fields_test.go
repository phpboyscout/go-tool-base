package generator

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fieldRule names what checks a manifest field, or says why nothing has to.
type fieldRule struct {
	checkedBy any
	unchecked string
}

func by(validator any) fieldRule { return fieldRule{checkedBy: validator} }

func because(reason string) fieldRule { return fieldRule{unchecked: reason} }

const (
	aBool      = "a bool"
	goLiteral  = "rendered as a Go string literal"
	quotedYAML = "rendered through escapeYAML"
	hashRecord = "compared with a file's hash, never rendered or used to find a file"
	directOnly = "refers to a direct download source, which the generator never renders"
)

// manifestFieldRules declares every field a manifest can hold (spec 0234 D12).
var manifestFieldRules = map[string]fieldRule{
	"properties.name":                                 by(ValidateName),
	"properties.description":                          by(ValidateDescription),
	"properties.features.name":                        because("looked up in the feature catalogue, whose own names are rendered"),
	"properties.features.enabled":                     because(aBool),
	"properties.features.options":                     by(validateFeatureOptions),
	"properties.env_prefix":                           by(ValidateEnvPrefix),
	"properties.update_policy":                        by(ValidateUpdatePolicy),
	"properties.update_check_interval":                by(ValidateUpdateCheckInterval),
	"properties.help.type":                            by(ValidateHelpType),
	"properties.help.slack_channel":                   by(ValidateSlackChannel),
	"properties.help.slack_team":                      by(ValidateSlackTeam),
	"properties.help.teams_channel":                   by(ValidateTeamsChannel),
	"properties.help.teams_team":                      by(ValidateTeamsTeam),
	"properties.telemetry.endpoint":                   by(ValidateTelemetryEndpoint),
	"properties.telemetry.otel_endpoint":              by(ValidateTelemetryEndpoint),
	"properties.signing.enabled":                      because(aBool),
	"properties.signing.external_key_email":           by(ValidateSigningExternalKeyEmail),
	"properties.signing.require_signature":            because(aBool),
	"properties.signing.require_checksum":             because(aBool),
	"properties.signing.key_source":                   by(ValidateSigningKeySource),
	"properties.signing.require_external_crosscheck":  because(aBool),
	"properties.signing.backend":                      by(ValidateSigningBackend),
	"properties.signing.key_id":                       by(ValidateSigningKeyID),
	"properties.signing.kms_region":                   by(ValidateSigningKMSRegion),
	"properties.signing.public_key":                   by(ValidateSigningPublicKey),
	"properties.signing.overlap.key_id":               by(validateOverlap),
	"properties.signing.overlap.public_key":           by(validateOverlap),
	"properties.signing.overlap.kms_region":           by(validateOverlap),
	"properties.chat.providers":                       by(validateManifestChat),
	"properties.chat.default.provider":                by(ValidateChatDefaultProvider),
	"properties.chat.default.model":                   because(quotedYAML),
	"properties.chat.default.base_url":                by(validateChatEndpoint),
	"properties.chat.default.api_version":             because(quotedYAML),
	"properties.chat.default.project":                 because(quotedYAML),
	"properties.chat.default.location":                because(quotedYAML),
	"properties.chat.tool_bridge":                     because(aBool),
	"properties.bootstrap.auto_initialise":            because(aBool),
	"properties.bootstrap.skip_config_check":          because(goLiteral),
	"properties.bootstrap.auxiliary_commands":         because(goLiteral),
	"properties.generator.ai":                         because(aBool),
	"properties.homebrew.tap":                         by(ValidateHomebrewTap),
	"properties.ci.component_source":                  by(ValidateCIComponentSource),
	"properties.templates.name":                       by(ValidateTemplateSource),
	"properties.templates.type":                       by(ValidateTemplateSource),
	"properties.templates.location":                   by(validateTemplateLocation),
	"properties.templates.ref":                        by(validateTemplateRef),
	"properties.templates.resolved":                   by(validateTemplateResolved),
	"properties.templates.fingerprint":                by(validateTemplateFingerprint),
	"properties.templates.hashes":                     because(hashRecord),
	"properties.module_path":                          by(ValidateModulePath),
	"properties.forge_credentials":                    because("read only by the project wizard, which checks it with ValidateForgeBackend"),
	"properties.config.layers":                        by(ValidateConfigStack),
	"properties.config.formats":                       by(ValidateConfigFormats),
	"properties.config.format":                        by(ValidateConfigFormats),
	"properties.config.sources.name":                  by(ValidateConfigSources),
	"properties.config.sources.kind":                  by(ValidateConfigSources),
	"properties.config.sources.required":              because(aBool),
	"properties.config.sources.writable":              because(aBool),
	"properties.config.key_case":                      by(ValidateConfigKeyCase),
	"properties.config.dir":                           by(ValidateConfigDir),
	"properties.config.file_only":                     by(validateManifestConfig),
	"properties.config.not_from_project":              by(validateManifestConfig),
	"properties.config_layers":                        by(ValidateConfigLayers),
	"properties.mcp.mode":                             because("any value is refused when the manifest is read (decodeManifest)"),
	"properties.mcp.withhold":                         by(ValidateMCPWithholdPath),
	"properties.mcp.enable":                           by(ValidateMCPWithholdPath),
	"properties.docs_layout":                          because("compared with diataxis; anything else is the flat layout"),
	"properties.module_published":                     because(aBool),
	"properties.external_commands.module":             by(ValidateExternalCommand),
	"properties.external_commands.version":            by(validateExternalVersion),
	"properties.external_commands.import_path":        by(validateExternalImportAndAlias),
	"properties.external_commands.alias":              by(validateExternalImportAndAlias),
	"properties.external_commands.attach.constructor": by(validateExternalAttach),
	"properties.external_commands.attach.args":        by(validateExternalAttach),
	"properties.external_commands.attach.wrap":        because(aBool),
	"properties.external_commands.attach.name":        by(validateExternalAttach),
	"properties.external_commands_adapter":            because(aBool),
	"release_source.type":                             by(ValidateReleaseSourceType),
	"release_source.backend":                          by(ValidateForgeBackend),
	"release_source.host":                             by(ValidateHost),
	"release_source.owner":                            by(ValidateOrg),
	"release_source.repo":                             by(ValidateRepoName),
	"release_source.private":                          because(aBool),
	"release_source.static.base_url":                  by(ValidateReleaseBaseURL),
	"release_source.direct.url_template":              because(directOnly),
	"release_source.direct.checksum_url_template":     because(directOnly),
	"release_source.direct.signature_url_template":    because(directOnly),
	"release_source.direct.version_url":               because(directOnly),
	"release_source.direct.version_format":            because(directOnly),
	"release_source.direct.version_key":               because(directOnly),
	"release_source.direct.pinned_version":            because(directOnly),
	"version.gtb":                                     because("compared with the running gtb's version, which is the one rendered"),
	"version.go":                                      by(ValidateGoVersion),
	"hashes":                                          because(hashRecord),
	"commands.name":                                   by(ValidateCommandName),
	"commands.description":                            by(ValidateDescription),
	"commands.long_description":                       by(ValidateLongDescription),
	"commands.aliases":                                because(goLiteral),
	"commands.hidden":                                 because(aBool),
	"commands.args":                                   by(ValidateArgs),
	"commands.arg_names":                              by(ValidateArgNames),
	"commands.hash":                                   because(hashRecord),
	"commands.hashes":                                 because(hashRecord),
	"commands.with_assets":                            because(aBool),
	"commands.with_initializer":                       because(aBool),
	"commands.with_config_validation":                 because(aBool),
	"commands.protected":                              because(aBool),
	"commands.mcp_enabled":                            because(aBool),
	"commands.mcp_hints.title":                        by(ValidateMCPTitle),
	"commands.mcp_hints.read_only":                    because(aBool),
	"commands.mcp_hints.destructive":                  because(aBool),
	"commands.mcp_hints.idempotent":                   because(aBool),
	"commands.mcp_hints.open_world":                   because(aBool),
	"commands.persistent_pre_run":                     because(aBool),
	"commands.pre_run":                                because(aBool),
	"commands.flags_hook":                             because(aBool),
	"commands.mutually_exclusive":                     because(goLiteral),
	"commands.required_together":                      because(goLiteral),
	"commands.flags.name":                             by(ValidateFlagName),
	"commands.flags.type":                             by(ValidateFlagType),
	"commands.flags.description":                      by(ValidateDescription),
	"commands.flags.persistent":                       because(aBool),
	"commands.flags.shorthand":                        by(ValidateFlagShorthand),
	"commands.flags.default":                          because(goLiteral + ", and as code only through ValidateFlagDefaultCode"),
	"commands.flags.default_is_code":                  because(aBool),
	"commands.flags.required":                         because(aBool),
	"commands.flags.hidden":                           because(aBool),
}

// badText is refused by every field that has a rule about its text.
const badText = "x`\"); f(\"\x00\")\n// ${{ }}"

// TestEveryManifestFieldIsDeclared fails for a manifest field missing from
// manifestFieldRules, for an entry whose field is gone, and for an entry that
// is wrong about whether the field is checked.
func TestEveryManifestFieldIsDeclared(t *testing.T) {
	t.Parallel()

	require.NoError(t, ValidateManifest(validManifest()), "the starting manifest must be valid, or every field looks checked")

	declared := map[string]bool{}

	walkManifestFields(reflect.TypeFor[Manifest](), "", map[reflect.Type]bool{}, func(field string, typ reflect.Type) {
		declared[field] = true

		rule, ok := manifestFieldRules[field]
		if !assert.True(t, ok, "%s is not in manifestFieldRules: name the function that validates it, or say why it needs none", field) {
			return
		}

		if typ.Kind() == reflect.Bool {
			assert.Equal(t, aBool, rule.unchecked, field)

			return
		}

		m := validManifest()
		setManifestField(reflect.ValueOf(m).Elem(), strings.Split(field, "."))

		if err := ValidateManifest(m); rule.checkedBy != nil {
			require.Error(t, err, "%s is declared as checked, and ValidateManifest accepts %q", field, badText)
		} else {
			require.NoError(t, err, "%s is checked: name the function in manifestFieldRules", field)
			assert.NotEmpty(t, rule.unchecked, field)
		}
	})

	for field := range manifestFieldRules {
		assert.True(t, declared[field], "%s is in manifestFieldRules and no longer in the manifest", field)
	}
}

func validManifest() *Manifest {
	return &Manifest{
		Properties: ManifestProperties{
			Name:     "tool",
			Features: []ManifestFeature{{Name: "ai", Enabled: true}},
			Signing: ManifestSigning{
				Enabled: true, Backend: "aws-kms", KeyID: "alias/one", KMSRegion: "eu-west-2", PublicKey: "internal/trustkeys/keys/one.asc",
				Overlap: &ManifestSigningOverlap{KeyID: "alias/two", PublicKey: "internal/trustkeys/keys/two.asc"},
			},
			Chat:      ManifestChat{Providers: []string{"claude"}, Default: ManifestChatDefault{Provider: "claude"}},
			Templates: []TemplateSource{{Name: "house", Type: TemplateSourceGit, Location: "https://gitlab.com/acme/templates.git", Ref: "main"}},
			Config:    ManifestConfig{Sources: []ManifestConfigSource{{Name: "extra", Kind: "vault"}}},
			ExternalCommands: []ManifestExternalCommand{{
				Module: "gitlab.com/acme/cmds", Version: "v1.0.0",
				Attach: []ManifestExternalAttach{{Constructor: "NewCmd", Args: []string{"props"}}},
			}},
		},
		ReleaseSource: ManifestReleaseSource{Type: "gitlab", Backend: "gitlab", Host: "gitlab.com", Owner: "acme", Repo: "tool"},
		Commands:      []ManifestCommand{{Name: "serve", Description: "Serves.", Flags: []ManifestFlag{{Name: "port", Type: "string"}}}},
	}
}

// walkManifestFields visits each value field under typ by its path in the YAML.
func walkManifestFields(typ reflect.Type, path string, within map[reflect.Type]bool, visit func(string, reflect.Type)) {
	switch typ.Kind() {
	case reflect.Pointer, reflect.Slice:
		walkManifestFields(typ.Elem(), path, within, visit)
	case reflect.Struct:
		if within[typ] {
			return
		}

		within[typ] = true

		for i := range typ.NumField() {
			if key := yamlKey(typ.Field(i)); key != "-" {
				walkManifestFields(typ.Field(i).Type, strings.TrimPrefix(path+"."+key, "."), within, visit)
			}
		}

		delete(within, typ)
	default:
		visit(path, typ)
	}
}

func yamlKey(f reflect.StructField) string {
	key, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")

	return key
}

// setManifestField puts badText in the field at path, making what it is in.
func setManifestField(v reflect.Value, path []string) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}

		setManifestField(v.Elem(), path)
	case reflect.Slice:
		if v.Len() == 0 {
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		}

		setManifestField(v.Index(0), path)
	case reflect.Struct:
		for i := range v.NumField() {
			if yamlKey(v.Type().Field(i)) == path[0] {
				setManifestField(v.Field(i), path[1:])

				return
			}
		}
	case reflect.Map:
		m := map[string]string{badText: badText}
		v.Set(reflect.ValueOf(m).Convert(v.Type()))
	default:
		v.SetString(badText)
	}
}
