package props

import (
	"slices"
	"time"

	"gitlab.com/phpboyscout/go/errorhandling"

	"gitlab.com/phpboyscout/go/forge"

	"gitlab.com/phpboyscout/go/features"
)

// FeatureID identifies a built-in feature that can be enabled or disabled.
type FeatureID = features.ID

const (
	UpdateCmd    = FeatureID("update")
	InitCmd      = FeatureID("init")
	McpCmd       = FeatureID("mcp")
	DocsCmd      = FeatureID("docs")
	AiCmd        = FeatureID("ai")
	DoctorCmd    = FeatureID("doctor")
	ConfigCmd    = FeatureID("config")
	ChangelogCmd = FeatureID("changelog")
	ManCmd       = FeatureID("man")
	PluginsCmd   = FeatureID("plugins")
)

// DefaultFeatures is the list of features enabled by default.
//
// It is derived from the feature registry rather than hand-written, so a feature
// declares its own default alongside its identity and the two cannot drift. Only
// builtin features may be default-enabled — see [ErrPluginDefaultOn].
func DefaultFeatures() []FeatureState {
	var states []FeatureState

	for _, d := range features.Default().Snapshot().Descriptors() {
		if d.DefaultOn() {
			states = append(states, Enable(d.FeatureID()))
		}
	}

	return states
}

// Feature represents the state of a feature (Enabled/Disabled).
//
// The ID field is serialised as "cmd", which is deliberate rather than an
// oversight: the field was named Cmd when every feature was a command, and
// [Tool.Features] is persisted in generator manifests and tool configs. Renaming
// the Go identifier is a compile-time event a downstream fixes once; renaming
// the wire key would silently stop older manifests loading. So the identifier
// moved and the tag did not.
type Feature struct {
	ID      FeatureID `json:"cmd"     yaml:"cmd"`
	Enabled bool      `json:"enabled" yaml:"enabled"`
}

// FeatureState is a functional option that mutates the list of features.
type FeatureState func([]Feature) []Feature

// SetFeatures applies a series of mutators to the standard default set.
func SetFeatures(mutators ...FeatureState) []Feature {
	var features []Feature

	// Apply defaults first
	for _, fn := range DefaultFeatures() {
		features = fn(features)
	}

	// Apply user overrides
	for _, fn := range mutators {
		features = fn(features)
	}

	return features
}

// Enable returns a FeatureState that enables the given command.
func Enable(cmd FeatureID) FeatureState {
	return func(features []Feature) []Feature {
		// Remove existing entry if present to avoid duplicates
		for i, f := range features {
			if f.ID == cmd {
				features = slices.Delete(features, i, i+1)

				break
			}
		}

		return append(features, Feature{ID: cmd, Enabled: true})
	}
}

// Disable returns a FeatureState that disables the given command.
func Disable(cmd FeatureID) FeatureState {
	return func(features []Feature) []Feature {
		// Remove existing entry if present to avoid duplicates
		for i, f := range features {
			if f.ID == cmd {
				features = slices.Delete(features, i, i+1)

				break
			}
		}

		return append(features, Feature{ID: cmd, Enabled: false})
	}
}

// ReleaseSource identifies the platform and repository where the tool's
// releases are published. Used by the self-update system to check for and
// download new versions. Supported types: "github", "gitlab", "bitbucket",
// "gitea", "codeberg", "direct".
//
// Type and Host address the connection, and become a [forge.Endpoint] at
// construction. Owner and Repo name what a provider is asked to operate on, and
// are passed per call rather than baked into the provider.
//
// Provider-specific settings — the direct provider's url_template and its
// siblings — are NOT here. They live in the tool's configuration under the
// source's own subtree (direct.url_template, and so on), which is what lets two
// sources of one type coexist. A Params map used to carry them; spec 0192
// removed it when go/forge v0.12.0 stopped reading one.
type ReleaseSource struct {
	Type    string `json:"type"    yaml:"type"`
	Host    string `json:"host"    yaml:"host"`
	Owner   string `json:"owner"   yaml:"owner"`
	Repo    string `json:"repo"    yaml:"repo"`
	Private bool   `json:"private" yaml:"private"`
	// BaseURL is the static release channel's one setting (spec 0203 D1): the
	// HTTPS location the pointer and the per-tag manifests are published under.
	// Read only when Type is ReleaseSourceStatic; the forge fields are unused then.
	BaseURL string `json:"base_url,omitempty" yaml:"base_url,omitempty"`
}

// ReleaseSourceStatic is the ReleaseSource.Type of the static release channel:
// releases discovered and retrieved from BaseURL with no forge involved.
const ReleaseSourceStatic = "static"

// SigningConfig holds tool-author configuration for self-update
// signature verification. The zero value is safe: with no embedded keys, no
// external key email and RequireSignature unset, no signature is required.
type SigningConfig struct {
	// EmbeddedKeys are ASCII-armored public keys baked into the binary,
	// typically via //go:embed in an internal trustkeys package. They are
	// the embedded trust anchor the SelfUpdater uses to verify the
	// signature over checksums.txt. Not serialised — keys are compile-time
	// build artefacts, never runtime config.
	EmbeddedKeys [][]byte `json:"-" yaml:"-"`

	// AnchorOnlyKeys are ASCII-armored public keys that join the trust set,
	// and so the embedded-versus-WKD cross-check, but never validate a
	// release signature. A rotation-authority key published beside the
	// release keys belongs here rather than in EmbeddedKeys.
	AnchorOnlyKeys [][]byte `json:"-" yaml:"-"`

	// RotationAuthorityKeys are minisign public keys, as a whole .pub file or
	// its bare "RW..." line, that may sign a rotation manifest, which adds and
	// revokes release keys on an installed binary's next update. None means the tool takes no
	// part in rotation. They never join the OpenPGP trust set (spec 0101 D15).
	RotationAuthorityKeys []string `json:"-" yaml:"-"`

	// RequireChecksum is the tool author's baseline for checksum enforcement,
	// consulted when neither config nor environment supplies one. It is a
	// pointer so "unset" is distinguishable from "explicitly false": nil
	// leaves the framework default (permissive), and a tool wanting
	// fail-closed verification from day one sets it true.
	//
	// It lives here, beside the other tool-author baselines, rather than as a
	// package variable in pkg/setup. The framework constructs the updater, so
	// a tool cannot pass an option to it — but it does own its Props, and
	// process-wide mutable state is not a configuration mechanism. Runtime
	// config (`update.require_checksum`) still overrides it.
	RequireChecksum *bool `json:"-" yaml:"-"`

	// RequireSignature is the baseline for update.require_signature: an update
	// with no valid signature fails. Nil leaves the framework default, off, so a
	// tool turns it on once a signed release has shipped (spec 0225).
	RequireSignature *bool `json:"-" yaml:"-"`

	// KeySource is the baseline for update.key_source: "embedded", "external"
	// or "both". Empty leaves KeySourceDefault.
	KeySource string `json:"-" yaml:"-"`

	// RequireExternalCrosscheck is the baseline for
	// update.require_external_crosscheck: an update fails when the WKD copy of
	// the release key cannot be fetched. Nil leaves the framework default, off.
	RequireExternalCrosscheck *bool `json:"-" yaml:"-"`

	// ExternalKeyEmail is the baseline for update.external_key_email, the WKD
	// identity whose published key is cross-checked against the embedded one.
	// Empty means no external leg.
	ExternalKeyEmail string `json:"-" yaml:"-"`
}

// PluginHostConfig is the plugin host's security settings. They are fixed when
// the tool is built and no config can change them (go-tool-base spec 0223 D68).
type PluginHostConfig struct {
	// Unverified is a host built with plugin verification off. A generated root
	// sets it from a Go constant, never a variable, so -ldflags -X cannot flip
	// it in a release pipeline.
	Unverified bool `json:"-" yaml:"-"`

	// KeySource is where the plugin key comes from: "embedded", "external" or
	// "both". Empty means PluginKeySourceDefault.
	KeySource string `json:"-" yaml:"-"`

	// KeyEmail is the plugin key's WKD address, which is never the release
	// key's, because update trusts every key published there. Empty means the
	// one email the plugin keys' user IDs share, which a generated root leaves
	// it as.
	KeyEmail string `json:"-" yaml:"-"`

	// Keys are the ASCII-armored public plugin keys.
	Keys [][]byte `json:"-" yaml:"-"`

	// Partners are the approved partners whose plugins also run, each
	// endorsed by a plugin key.
	Partners []PluginPartner `json:"-" yaml:"-"`

	// RevocationAuthority is the minisign public key that signs the tool's
	// plugin revocation lists, as a whole .pub file or its bare "RW..." line.
	// It signs nothing else. With none, the host reads and keeps no list.
	RevocationAuthority string `json:"-" yaml:"-"`

	// RevocationList and RevocationListSignature are the plugin revocation
	// list known when the tool was built, and its minisign signature by
	// RevocationAuthority.
	RevocationList          []byte `json:"-" yaml:"-"`
	RevocationListSignature []byte `json:"-" yaml:"-"`

	// RevocationListURL is where the keys site publishes the current list. The
	// host fetches it only where it already uses the network, never at launch.
	RevocationListURL string `json:"-" yaml:"-"`
}

// PluginKeySourceDefault is the plugin key source of a tool that names none.
const PluginKeySourceDefault = "embedded"

// PluginPartner is a partner's public key and the plugin key's endorsement
// of it: an armored detached signature over the key's primary fingerprint.
type PluginPartner struct {
	Name        string `json:"-" yaml:"-"`
	Key         []byte `json:"-" yaml:"-"`
	Endorsement []byte `json:"-" yaml:"-"`
}

// KeySourceDefault is the update.key_source a tool gets when neither config nor
// SigningConfig.KeySource names one.
const KeySourceDefault = "both"

// BoolPtr returns a pointer to v, for the tri-state baselines on Tool
// (RequireChecksum) that distinguish unset from explicitly false. A generated
// root command uses it in a struct literal, where a variable would need a
// package-level declaration.
func BoolPtr(v bool) *bool { return &v }

// BootstrapPolicy governs how the framework treats configuration bootstrap and
// the missing-config gate in the root pre-run. The zero value reproduces the
// historical behaviour: a missing config file is a hard error when the init
// feature is enabled.
//
// Neither knob skips the framework bootstrap itself (config load, telemetry,
// update check) — they only relax the missing-config *outcome*, preserving the
// "bootstrap always runs" invariant established by the
// 2026-06-12-bootstrap-prerun-traversal spec.
type BootstrapPolicy struct {
	// AutoInitialise, when true and the init feature is enabled, runs a
	// non-interactive init (writing the default config) instead of failing when
	// no config file is found, then continues with the freshly written config.
	AutoInitialise bool `json:"auto_initialise,omitempty" yaml:"auto_initialise,omitempty"`

	// SkipConfigCheck lists commands whose missing-config hard-fail is relaxed
	// to a tolerant load: the pre-run falls back to the embedded default config
	// rather than erroring, so the command's own PreRunE can manage bootstrap.
	// An entry matches a command when it equals either the command's Name() or
	// its full CommandPath() (e.g. "studio" or "krites studio") — the latter
	// disambiguates same-named commands at different tree levels. A command may
	// also be marked via the setup.SkipConfigCheck annotation; either mechanism
	// relaxes the check.
	SkipConfigCheck []string `json:"skip_config_check,omitempty" yaml:"skip_config_check,omitempty"`

	// AuxiliaryCommands lists commands that take the root pre-run's auxiliary
	// fast path: the framework bootstrap — config load, telemetry consent,
	// collector wiring, update check — is skipped entirely (only the --debug
	// flag is still honoured for logging). Cobra's own generated help,
	// completion and __complete commands take this path automatically; the
	// list lets a downstream tool extend the set (e.g. for its own
	// bootstrap-free plumbing commands) without a framework release.
	//
	// This is stronger than SkipConfigCheck: an auxiliary command runs with
	// props.Config left nil, so it must read nothing from configuration.
	// Entries match a command's Name() or full CommandPath(), the same
	// semantics as SkipConfigCheck.
	AuxiliaryCommands []string `json:"auxiliary_commands,omitempty" yaml:"auxiliary_commands,omitempty"`
}

// MatchesSkipList reports whether a command identified by name and path is
// listed in SkipConfigCheck. An entry may be a bare Name() or a full
// CommandPath(); either equality relaxes the missing-config check. Empty
// entries never match. The annotation half (setup.SkipConfigCheck) is evaluated
// separately by the root pre-run to avoid a props->setup import cycle.
func (b BootstrapPolicy) MatchesSkipList(name, path string) bool {
	return matchesCommandList(b.SkipConfigCheck, name, path)
}

// MatchesAuxiliaryList reports whether a command identified by name and path
// is listed in AuxiliaryCommands, using the same Name()/CommandPath() equality
// semantics as MatchesSkipList.
func (b BootstrapPolicy) MatchesAuxiliaryList(name, path string) bool {
	return matchesCommandList(b.AuxiliaryCommands, name, path)
}

// matchesCommandList reports whether any non-empty entry equals the command's
// bare name or its full command path.
func matchesCommandList(entries []string, name, path string) bool {
	for _, entry := range entries {
		if entry == "" {
			continue
		}

		if entry == name || entry == path {
			return true
		}
	}

	return false
}

// Tool holds metadata about the CLI tool: its identity, feature flags,
// release source for self-updates, help channel configuration, and
// telemetry settings. It is embedded in Props and passed to all commands.
type Tool struct {
	Name        string                   `json:"name" yaml:"name"`
	Summary     string                   `json:"summary" yaml:"summary"`
	Description string                   `json:"description" yaml:"description"`
	Features    []Feature                `json:"features" yaml:"features"`
	Help        errorhandling.HelpConfig `json:"-" yaml:"-"`

	// Bootstrap groups config-bootstrap lifecycle policy — auto-initialisation
	// and per-command relaxation of the missing-config gate. Zero value is
	// safe and reproduces historical behaviour. See BootstrapPolicy.
	Bootstrap BootstrapPolicy `json:"bootstrap,omitempty" yaml:"bootstrap,omitempty"`

	// Config declares the tool's configuration stack and its order. See
	// ConfigSpec and ResolveConfigLayers.
	Config ConfigSpec `json:"config,omitempty" yaml:"config,omitempty"`

	// ConfigLayers declares which layers of the configuration stack this tool
	// wires, resolved in the framework's order whatever order it lists.
	//
	// Deprecated: use Config.Layers, whose order is the precedence (spec 0204
	// D13).
	ConfigLayers []ConfigLayer `json:"config_layers,omitempty" yaml:"config_layers,omitempty"`
	// MCP is the publication mode of the tool's MCP server; the zero value is
	// compact. See MCPConfig.
	MCP MCPConfig `json:"mcp,omitempty" yaml:"mcp,omitempty"`

	// ReleaseSource is the source of truth for the tool's releases; see
	// ReleaseSource for the supported types.
	ReleaseSource ReleaseSource `json:"release_source" yaml:"release_source"`

	// ReleaseProvider, when non-nil, is the release backend the self-update
	// subsystem uses, taking precedence over ReleaseSource.Type registry
	// lookup. It is a runtime-only dependency-injection seam — for tests
	// (see go/forge/test) and custom/embedded providers — and is
	// never serialised. Production tools leave it nil and are resolved from the
	// release registry by ReleaseSource.Type as before.
	ReleaseProvider forge.Provider `json:"-" yaml:"-"`

	// UpdatePolicy is the tool author's baseline self-update posture
	// (disabled / prompt / enabled). The zero value normalises to
	// UpdatePolicyDisabled — the framework default — so a tool does not
	// force updates out of the box. Overridable at runtime by the
	// `update.policy` config key. See ResolveUpdatePolicy.
	UpdatePolicy UpdatePolicy `json:"update_policy,omitempty" yaml:"update_policy,omitempty"`

	// UpdateCheckInterval is the tool author's baseline throttle between
	// self-update checks. The zero value means "use the framework default"
	// (setup.DefaultCheckInterval, 24h) — it is NOT interpreted as
	// "check every run". Overridable at runtime by the `update.check_interval`
	// config key (where "0"/"0s" does mean every run). See
	// setup.ResolveCheckInterval.
	UpdateCheckInterval time.Duration `json:"update_check_interval,omitempty" yaml:"update_check_interval,omitempty"`

	// Telemetry holds tool-author telemetry configuration.
	// Zero-value is safe — tools that don't set it are unaffected.
	Telemetry TelemetryConfig `json:"telemetry" yaml:"telemetry"`

	// Signing holds tool-author self-update signature configuration.
	// Zero-value is safe — verification stays dormant until keys and/or
	// require_signature are configured.
	Signing SigningConfig `json:"-" yaml:"-"`

	// Plugins holds what the plugin host fixes when the tool is built. The
	// zero value verifies every plugin and trusts no key, so it runs none.
	Plugins PluginHostConfig `json:"-" yaml:"-"`

	// EnvPrefix is the environment variable prefix used by the config package.
	// When set, only env vars starting with this prefix (e.g., "GTB_") are
	// considered for config overrides. Empty means no prefix (all env vars match).
	EnvPrefix string `json:"env_prefix,omitempty" yaml:"env_prefix,omitempty"`

	// InstallHint is shown when a feature requires a full release binary
	// (e.g. embedded docs) that the running binary lacks. Set it to your
	// tool's recommended installation command. When empty, a generic
	// message referencing Name is shown — the framework never assumes a
	// particular installer.
	InstallHint string `json:"install_hint,omitempty" yaml:"install_hint,omitempty"`
}

// GetReleaseSource returns the release source type, owner, and repo.
func (t Tool) GetReleaseSource() (sourceType, owner, repo string) {
	return t.ReleaseSource.Type, t.ReleaseSource.Owner, t.ReleaseSource.Repo
}
