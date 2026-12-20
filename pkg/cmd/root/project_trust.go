package root

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gitlab.com/phpboyscout/go/config"

	"gitlab.com/phpboyscout/go-tool-base/pkg/chat"
	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
	"gitlab.com/phpboyscout/go-tool-base/pkg/logger"
	p "gitlab.com/phpboyscout/go-tool-base/pkg/props"
	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

// protectedProjectConfigKeys are the security-sensitive configuration paths that
// an UNTRUSTED project-local ".<tool>.yaml" is not allowed to set. A cloned
// repository must not be able to silently downgrade self-update verification or
// flip telemetry consent simply by shipping one of these keys — so they are
// stripped from the project-local layer until the directory is trusted via
// `<tool> config trust`. Credentials are handled separately by the "auth"
// segment rule in isProtectedProjectKey; these are the exact scalar/section
// paths reachable by the update and telemetry resolution chains
// (pkg/setup/update.go, buildTelemetryCollector).
var protectedProjectConfigKeys = []string{
	setup.ConfigKeyUpdateRequireSignature,
	setup.ConfigKeyUpdateRequireChecksum,
	setup.ConfigKeyUpdateRequireExternalCrosscheck,
	setup.ConfigKeyUpdatePolicy,
	setup.ConfigKeyUpdateKeySource,
	setup.ConfigKeyUpdateExternalKeyEmail,
	setup.ConfigKeyUpdateRotationEnabled,
	setup.ConfigKeyTelemetryEnabled,
	setup.ConfigKeyTelemetryConsent,
}

// protectedProjectKeys is protectedProjectConfigKeys plus the credential
// subtrees carried as literal API keys, read from the packages that declare
// them.
func protectedProjectKeys() []string {
	keys := slices.Clone(protectedProjectConfigKeys)
	for _, k := range chat.ProviderCredentialKeys() {
		keys = append(keys, k.Root)
	}

	return append(keys, credentialposture.DualCredential("bitbucket").Password)
}

// isProtectedProjectKey reports whether the dotted path full is one an untrusted
// project-local layer must not set. Any segment named "auth" is protected, which
// covers every provider's credential subtree (github.auth.value, gitlab.auth.env,
// …) without enrolling each provider by name.
//
// The comparison folds as the store does, because the store folds a file's keys
// only after this filter has seen them. It folds in exact mode too: a tool there
// reads one spelling, and any other it loses is warned about and config trust
// restores it.
func isProtectedProjectKey(full string) bool {
	folded := strings.ToLower(full)

	segments := strings.Split(folded, ".")
	if folded == configSourcesKey || slices.Contains(segments, "auth") || isPluginHostKey(segments) {
		return true
	}

	return slices.ContainsFunc(protectedProjectKeys(), func(key string) bool {
		return folded == strings.ToLower(key)
	})
}

// isPluginHostKey covers the plugin host's settings and every secret pointer
// under plugins.<name>, so an untrusted project file can neither redirect a
// plugin's secret nor supply one (spec 0223 D63, D66). It needs no trust file:
// a key is protected whether or not a plugin lists it.
func isPluginHostKey(segments []string) bool {
	switch {
	case segments[0] == "plugin_host":
		return true
	case segments[0] == "plugins" && len(segments) > 2:
		return slices.Contains([]string{"env", "keychain", "value"}, segments[len(segments)-1])
	default:
		return false
	}
}

// stripProtectedKeys removes every security-sensitive key from a decoded config
// document in place and returns the dotted paths it removed, sorted for stable
// reporting.
func stripProtectedKeys(doc map[string]any) []string {
	return stripKeys(doc, func(full string, _ any) bool { return isProtectedProjectKey(full) })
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

// untrustedProjectFilter is the filter for a project-local file nobody has
// trusted.
func untrustedProjectFilter(codec config.Codec, log logger.Logger, tool string, rule notFromProject) trustFilterCodec {
	return trustFilterCodec{
		base:    codec,
		log:     log,
		warning: "ignoring security-sensitive keys from an untrusted project-local config file",
		hint:    "run '" + tool + " config trust' to trust this file if you authored it; keys the tool keeps out of project files stay ignored",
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
func projectLayerBackend(props *p.Props, fsys config.FS, projectPath string, codec config.Codec, rule notFromProject) config.Backend {
	trusted, err := setup.IsProjectConfigTrusted(props.FS, props.Tool, projectPath)
	if err != nil {
		props.Logger.Debug("project config trust check failed; treating as untrusted", "error", err)
	}

	if trusted {
		props.Logger.Debug("project config layer trusted", "file", projectPath)

		return config.NewCodecBackend(fsys, projectPath, withoutSourcePointers(codec, props.Logger, projectPath, rule))
	}

	return config.NewCodecBackend(fsys, projectPath, untrustedProjectFilter(codec, props.Logger, props.Tool.Name, rule))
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
