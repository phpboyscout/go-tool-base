package root

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/forge"
	"gitlab.com/phpboyscout/go/observability/otelcore"

	"gitlab.com/phpboyscout/go-tool-base/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
	setupforge "gitlab.com/phpboyscout/go-tool-base/pkg/setup/forge"
	"gitlab.com/phpboyscout/go-tool-base/pkg/vcs"
)

// protectedProjectConfigKeys are the paths an untrusted project-local file may
// not set: update verification, telemetry consent, and every setting that
// chooses where a credential, a prompt or a telemetry event is sent. Forge
// sections and the "auth" segment are matched by rule in isProtectedProjectKey.
var protectedProjectConfigKeys = []string{
	setup.ConfigKeyUpdateRequireSignature,
	setup.ConfigKeyUpdateRequireChecksum,
	setup.ConfigKeyUpdateRequireExternalCrosscheck,
	setup.ConfigKeyUpdatePolicy,
	setup.ConfigKeyUpdateCheckInterval,
	configKeyCI,
	setup.ConfigKeyUpdateKeySource,
	setup.ConfigKeyUpdateExternalKeyEmail,
	setup.ConfigKeyUpdateChecksumAssetName,
	setup.ConfigKeyUpdateSignatureAssetName,
	setup.ConfigKeyUpdateRotationEnabled,
	setup.ConfigKeyTelemetryEnabled,
	setup.ConfigKeyTelemetryConsent,
	setup.ConfigKeyTelemetryLocalOnly,
	vcs.ConfigKeyProvider,
	configKeyAIProvider,
	chat.ConfigKeyAIBaseURL,
	chat.ConfigKeyAIProject,
	chat.ConfigKeyAILocation, // part of the Vertex hostname
	chat.ConfigKeyAIFallback,
	chat.ConfigKeyAIClaudeLocal,
	configSourcesKey,
}

const (
	configKeyAIProvider = "ai.provider"
	configKeyCI         = "ci"
	forgeTypeDirect     = "direct"
)

// protectedProjectKeys is protectedProjectConfigKeys plus the credential
// subtrees and telemetry addresses, read from the packages that declare them.
func protectedProjectKeys() []string {
	keys := slices.Clone(protectedProjectConfigKeys)
	for _, k := range chat.ProviderCredentialKeys() {
		keys = append(keys, k.Root)
	}

	for _, section := range []string{
		otelcore.Root,
		otelcore.Root + "." + otelcore.SignalTracing,
		otelcore.Root + "." + otelcore.SignalMetrics,
		otelcore.Root + "." + otelcore.SignalLogs,
	} {
		keys = append(keys, section+".endpoint", section+".headers", section+".insecure")
	}

	bitbucket := credentialposture.DualCredential("bitbucket")

	return append(keys, bitbucket.User, bitbucket.Password, bitbucket.Keychain)
}

// isProtectedProjectKey reports whether an untrusted project-local layer must
// not hold full with this value. Any segment named "auth" is protected, which
// covers every provider's credential subtree without enrolling each by name.
//
// The comparison folds as the store does, because the store folds a file's keys
// only after this filter has seen them. It folds in exact mode too: a tool there
// reads one spelling, and any other it loses is warned about and config trust
// restores it.
func isProtectedProjectKey(full string, value any) bool {
	folded := strings.ToLower(full)

	segments := strings.Split(folded, ".")
	if slices.Contains(segments, "auth") || isForgeAddressKey(segments) || isPluginHostKey(segments) {
		return true
	}

	keys := protectedProjectKeys()
	if slices.Contains(keys, folded) {
		return true
	}

	return !isMap(value) && isAboveProtectedKey(folded, segments, keys)
}

// isAboveProtectedKey reports whether folded is a section holding protected
// keys. A bare value there replaces the whole section, the user's own protected
// settings included.
func isAboveProtectedKey(folded string, segments, keys []string) bool {
	if len(segments) == 1 && isForge(folded) {
		return true
	}

	return slices.ContainsFunc(keys, func(key string) bool {
		return strings.HasPrefix(key, folded+".")
	})
}

func isMap(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any:
		return true
	default:
		return false
	}
}

// isForgeAddressKey covers the address of every forge the binary knows, for the
// default source and a named one. The direct source is an address throughout.
func isForgeAddressKey(segments []string) bool {
	if segments[0] == forgeTypeDirect {
		return true
	}

	return isForge(segments[0]) && slices.Contains(segments[1:], "url")
}

func isForge(name string) bool {
	_, known := setupforge.ModuleFor(name)

	return known || forge.Registered(name)
}

// isPluginHostKey covers the plugin host's settings and every plugin's section
// (spec 0223 D63, D66).
func isPluginHostKey(segments []string) bool {
	return segments[0] == "plugin_host" || segments[0] == "plugins"
}

// stripProtectedKeys removes every security-sensitive key from a decoded config
// document in place and returns the dotted paths it removed, sorted for stable
// reporting.
func stripProtectedKeys(doc map[string]any) []string {
	return stripKeys(doc, isProtectedProjectKey)
}

// stripKeys removes the keys matching protected from every map in a decoded
// document, and returns their dotted paths as the file spells them, sorted.
func stripKeys(doc map[string]any, protected func(full string, value any) bool) []string {
	var removed []string

	walk(doc, "", func(full string, value any) step {
		if protected(full, value) {
			removed = append(removed, full)

			return remove
		}

		return descend
	})
	sort.Strings(removed)

	return removed
}

// walkEntries reports whether visit holds for any key below v.
func walkEntries(v any, prefix string, visit func(full string, value any) bool) bool {
	return walk(v, prefix, func(full string, value any) step {
		if visit(full, value) {
			return stop
		}

		return descend
	})
}

type step int

const (
	descend step = iota
	remove
	stop
)

// walk visits every key below each container a codec can produce, in place,
// and reports whether a visit stopped it. yaml.v3 yields map[any]any for a map
// with any non-string key, and the store accepts that form. Keys render as the
// store's own stringKey renders them; a list item keeps its list's path.
func walk(v any, prefix string, visit func(full string, value any) step) bool {
	switch node := v.(type) {
	case map[string]any:
		for k, child := range node {
			if walkEntry(k, child, prefix, visit, func() { delete(node, k) }) {
				return true
			}
		}
	case map[any]any:
		for k, child := range node {
			if walkEntry(fmt.Sprint(k), child, prefix, visit, func() { delete(node, k) }) {
				return true
			}
		}
	case []any:
		for _, item := range node {
			if walk(item, prefix, visit) {
				return true
			}
		}
	}

	return false
}

func walkEntry(key string, value any, prefix string, visit func(string, any) step, del func()) bool {
	full := key
	if prefix != "" {
		full = prefix + "." + key
	}

	switch visit(full, value) {
	case remove:
		del()

		return false
	case stop:
		return true
	default:
		return walk(value, full, visit)
	}
}

// trustFilterCodec is a read-only config codec that decodes exactly like the
// codec the file's extension chose (spec 0204 D17) but strips the security-sensitive keys an untrusted
// file is not permitted to set, warning once per decode about what it ignored.
// It deliberately does NOT implement EditingCodec, so the backend built from it
// is not a write target: writes to a project-local file that the user has not
// trusted route to the user's own config instead of the repository file.
type trustFilterCodec struct {
	base    config.Codec
	log     logger.Logger
	warning string
	hint    string
	rule    notFromProject
}

// PreservesComments implements config.CommentPreservingCodec.
func (c trustFilterCodec) PreservesComments() bool { return preservesComments(c.base) }

// Decode implements config.Codec.
func (c trustFilterCodec) Decode(path string, src []byte) ([]map[string]any, error) {
	docs, err := c.base.Decode(path, src)
	if err != nil {
		return docs, err
	}

	var ignored []string

	for _, doc := range docs {
		if doc == nil {
			continue
		}

		ignored = append(ignored, stripProtectedKeys(doc)...)
	}

	ignored = append(ignored, c.rule.strip(docs)...)

	if len(ignored) > 0 && c.log != nil {
		sort.Strings(ignored)
		c.log.Warn(c.warning, "file", path, "keys", strings.Join(ignored, ", "), "hint", c.hint)
	}

	return docs, nil
}

// untrustedProjectHint names config trust only in a tool that has the command.
func untrustedProjectHint(props *p.Props) string {
	if !props.GetFeatures().Enabled(p.ConfigCmd) {
		return "to use one, set it in your own config file, an environment variable or a flag"
	}

	return "run '" + props.Tool.Name + " config trust' to trust this file if you authored it; keys the tool keeps out of project files stay ignored"
}

// untrustedProjectFilter is the filter for a project-local file nobody has
// trusted.
func untrustedProjectFilter(codec config.Codec, log logger.Logger, hint string, rule notFromProject) trustFilterCodec {
	return trustFilterCodec{
		base:    codec,
		log:     log,
		warning: "ignoring security-sensitive keys from an untrusted project-local config file",
		hint:    hint,
		rule:    rule,
	}
}

// checkoutHomeFilter wraps the codec of a user config file whose directory is
// inside a git checkout. The file may have come from the repository, so
// its security-sensitive keys are stripped as an untrusted project file's are.
// Unlike that file it stays a write target, because it is still the user's own
// config: an edit applies to the source bytes, so the stripped keys survive it.
func checkoutHomeFilter(codec config.Codec, log logger.Logger) config.Codec {
	filter := trustFilterCodec{
		base:    codec,
		log:     log,
		warning: "ignoring security-sensitive keys from a user config file inside a git checkout",
		hint:    "the file may have come from the repository; set these keys through environment variables or flags",
	}

	if editing, ok := codec.(config.EditingCodec); ok {
		return editingTrustFilter{EditingCodec: editing, filter: filter}
	}

	return filter
}

type editingTrustFilter struct {
	config.EditingCodec
	filter trustFilterCodec
}

// PreservesComments implements config.CommentPreservingCodec.
func (f editingTrustFilter) PreservesComments() bool { return f.filter.PreservesComments() }

// Decode implements config.Codec.
func (f editingTrustFilter) Decode(path string, src []byte) ([]map[string]any, error) {
	return f.filter.Decode(path, src)
}

// projectLayerBackend builds the store backend for a discovered project-local
// config file, choosing between full trust and the stripped, read-only view
// based on the per-user trust store. A trusted file behaves exactly as a normal
// highest-precedence writable YAML layer; an untrusted one is decoded through
// trustFilterCodec so its security-sensitive keys are ignored.
func projectLayerBackend(opts ConfigLoadOptions, fsys config.FS, codec config.Codec) config.Backend {
	props, projectPath, rule := opts.Props, opts.ProjectConfigPath, opts.notFromProject()

	trusted, err := setup.IsProjectConfigTrusted(props.FS, props.Tool, projectPath)
	if err != nil {
		props.Logger.Debug("project config trust check failed; treating as untrusted", "error", err)
	}

	props.UntrustedProjectConfig = ""

	if trusted {
		props.Logger.Debug("project config layer trusted", "file", projectPath)

		return config.NewCodecBackend(fsys, projectPath, withoutSourcePointers(codec, props.Logger, projectPath, rule))
	}

	props.UntrustedProjectConfig = projectPath

	if projectPath == opts.trusting {
		// Only what trust won't admit is worth a warning.
		return config.NewCodecBackend(fsys, projectPath, trustFilterCodec{base: withoutSourcePointers(codec, props.Logger, projectPath, rule)})
	}

	return config.NewCodecBackend(fsys, projectPath, untrustedProjectFilter(codec, props.Logger, untrustedProjectHint(props), rule))
}

// configSourcesKey is the subtree that says where configuration comes from
// (spec 0204 D5). A project file may never set it, trusted or not.
const configSourcesKey = "config.sources"

// stripSourcePointers removes config.sources from a decoded document and
// reports it when it was there.
func stripSourcePointers(doc map[string]any) []string {
	return stripKeys(doc, func(full string, _ any) bool {
		return strings.ToLower(full) == configSourcesKey
	})
}

// withoutSourcePointers wraps a trusted project file's codec so it drops
// config.sources and nothing else: config trust admits every other key, but
// trusting a repository to choose where configuration comes from is a larger
// act than trusting its settings. An editing codec stays one, so the trusted
// file is still a write target.
func withoutSourcePointers(codec config.Codec, log logger.Logger, path string, rule notFromProject) config.Codec {
	filter := sourcePointerFilter{base: codec, log: log, path: path, rule: rule}

	if editing, ok := codec.(config.EditingCodec); ok {
		return editingSourcePointerFilter{EditingCodec: editing, filter: filter}
	}

	return filter
}

type sourcePointerFilter struct {
	base config.Codec
	log  logger.Logger
	path string
	rule notFromProject
}

// PreservesComments implements config.CommentPreservingCodec.
func (f sourcePointerFilter) PreservesComments() bool { return preservesComments(f.base) }

// Decode implements config.Codec.
func (f sourcePointerFilter) Decode(path string, src []byte) ([]map[string]any, error) {
	docs, err := f.base.Decode(path, src)
	if err != nil {
		return docs, err
	}

	for _, doc := range docs {
		if doc != nil && len(stripSourcePointers(doc)) > 0 && f.log != nil {
			f.log.Warn("ignoring config.sources from a project-local config file; trust does not admit where configuration comes from",
				"file", f.path)
		}
	}

	if dropped := f.rule.strip(docs); len(dropped) > 0 && f.log != nil {
		f.log.Warn("ignoring keys this tool keeps out of project-local config files; trust does not admit them",
			"file", f.path, "keys", strings.Join(dropped, ", "), "hint", "set them in your own config instead")
	}

	return docs, nil
}

type editingSourcePointerFilter struct {
	config.EditingCodec
	filter sourcePointerFilter
}

// PreservesComments implements config.CommentPreservingCodec.
func (f editingSourcePointerFilter) PreservesComments() bool { return f.filter.PreservesComments() }

// Decode implements config.Codec.
func (f editingSourcePointerFilter) Decode(path string, src []byte) ([]map[string]any, error) {
	return f.filter.Decode(path, src)
}

// Apply implements config.EditingCodec, refusing a write of a key this file
// may never set (spec 0231 D4).
func (f editingSourcePointerFilter) Apply(path string, src []byte, edits []config.Edit) ([]byte, error) {
	if err := f.filter.rule.refuse(path, edits); err != nil {
		return nil, err
	}

	return f.EditingCodec.Apply(path, src, edits)
}

// userConfigInCheckout returns a test for whether a config path is in the
// user's config directory while that directory is inside a git checkout, as it
// is when the home directory is a CI job's working tree.
func userConfigInCheckout(props *p.Props) func(path string) bool {
	dir := setup.ConfigDir(props.Tool)
	if !setup.DirInCheckout(props.FS, dir) {
		return func(string) bool { return false }
	}

	return func(path string) bool {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}

		rel, err := filepath.Rel(dir, path)

		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
}
