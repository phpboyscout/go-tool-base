package pluginhost

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"gitlab.com/phpboyscout/go-tool-base/pkg/setup"
)

const pluginDefault = "its own default"

// fixedLayers is a config backend whose layers are already read.
type fixedLayers []config.Layer

func (fixedLayers) ID() string { return "trusted-config" }

func (l fixedLayers) Load(context.Context, []config.Layer) ([]config.Layer, error) { return l, nil }

func (fixedLayers) Capabilities() config.Capabilities { return config.Capabilities{} }

// withoutUntrusted is view without the layers of a project config file nobody
// has trusted, or view itself when there is none.
func (h *Host) withoutUntrusted(ctx context.Context, view config.Reader) (config.Reader, error) {
	if h.UntrustedConfig == nil || h.UntrustedConfig() == "" {
		return view, nil
	}

	pinned, ok := view.(interface{ Snapshot() *config.Snapshot })
	if !ok {
		return nil, errors.Wrap(ErrConfigRefused, "the config does not say which file each value comes from")
	}

	file := h.UntrustedConfig()
	layers := slices.DeleteFunc(pinned.Snapshot().Layers(), func(l config.Layer) bool { return isFile(l.Source, file) })

	store, err := config.NewStore(ctx,
		h.Tool.ResolvedConfigSpec().WithKeyCase([]config.StoreOption{config.WithBackend(fixedLayers(layers))})...)
	if err != nil {
		return nil, errors.Wrap(err, "reading the plugin's config without the untrusted project file")
	}

	return store.View(), nil
}

func isFile(s config.Source, file string) bool { return s.Kind == config.SourceFile && s.Name == file }

// ignoredSettings is each setting file supplies in full for one of keys,
// grouped by where r takes the value from instead.
func (r configReader) ignoredSettings(full config.Reader, file string, md protoreflect.MessageDescriptor, keys []*pluginv1.ConfigKey) map[string][]string {
	ignored := map[string][]string{}

	for _, k := range keys {
		if r.readsTheSame(full, md, k) {
			continue
		}

		for _, setting := range r.settingsFrom(full, file, k.GetKey()) {
			from := r.sourceOf(setting, k.GetKey())
			if !slices.Contains(ignored[from], setting) {
				ignored[from] = append(ignored[from], setting)
			}
		}
	}

	return ignored
}

// readsTheSame reports whether k gives the plugin the same value from full.
func (r configReader) readsTheSame(full config.Reader, md protoreflect.MessageDescriptor, k *pluginv1.ConfigKey) bool {
	if r.view.IsSet(k.GetKey()) != full.IsSet(k.GetKey()) {
		return false
	}

	if !full.IsSet(k.GetKey()) {
		return true
	}

	read := func(view config.Reader) (any, error) {
		value, _, err := configReader{view: view, exact: r.exact, host: true}.place(md, strings.Split(k.GetField(), "."), k.GetKey())

		return value, err
	}

	theirs, err := read(full)
	if err != nil {
		return false
	}

	ours, err := read(r.view)

	return err == nil && reflect.DeepEqual(theirs, ours)
}

// settingsFrom is each setting at, below or above key that file changes.
func (r configReader) settingsFrom(full config.Reader, file, key string) []string {
	pinned, ok := full.(interface{ Snapshot() *config.Snapshot })
	if !ok {
		return nil
	}

	fold := strings.ToLower
	if r.exact {
		fold = func(s string) string { return s }
	}

	var settings []string

	for _, layer := range pinned.Snapshot().Layers() {
		if !isFile(layer.Source, file) {
			continue
		}

		for path := range layer.Leaves() {
			if related(fold(key), fold(path)) && !reflect.DeepEqual(full.Get(path), r.view.Get(path)) {
				settings = append(settings, path)
			}
		}
	}

	return settings
}

// sourceOf says in words where r's value for setting, or else for key, comes
// from.
func (r configReader) sourceOf(setting, key string) string {
	origin, ok := r.view.(interface {
		DefinedIn(path string) []config.Source
	})
	if !ok {
		return pluginDefault
	}

	sources := origin.DefinedIn(setting)
	if _, isMap := r.view.Get(key).(map[string]any); len(sources) == 0 && !isMap {
		sources = origin.DefinedIn(key)
	}

	if len(sources) == 0 {
		return pluginDefault
	}

	if last := sources[len(sources)-1]; last.Kind != config.SourceDefault {
		return last.String()
	}

	return "the tool's default"
}

// warnIgnored tells the user, in the tool's log format, which settings the
// plugin does not take from an untrusted project file. It writes to stderr
// itself, so no log level hides it, and names no value.
func (h *Host) warnIgnored(stderr io.Writer, name string, view config.Reader, ignored map[string][]string) {
	const msg = "a plugin is not using settings from a project file nobody has trusted"

	hint := "check the file, then set what the plugin needs in your own config file or an environment variable"
	if h.HasConfigTrust {
		hint = fmt.Sprintf("check the file, then run '%s config trust' to let the plugin use it", h.Tool.Name)
	}

	for _, from := range slices.Sorted(maps.Keys(ignored)) {
		var handler slog.Handler

		switch view.GetString(setup.ConfigKeyLogFormat) {
		case "json":
			handler = slog.NewJSONHandler(stderr, nil)
		case "logfmt":
			handler = slog.NewTextHandler(stderr, nil)
		default:
			_, _ = fmt.Fprintf(stderr, "WARN %s is not using %s from %q, because nobody has trusted that file.\n"+
				"     %s may use the file's value, while the plugin uses %s.\n     Please %s.\n",
				name, quoteAll(ignored[from]), h.UntrustedConfig(), h.Tool.Name, from, hint)

			continue
		}

		slog.New(handler).Warn(msg, "plugin", name, "file", h.UntrustedConfig(), "settings", ignored[from], "plugin_uses", from, "hint", hint)
	}
}

func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = fmt.Sprintf("%q", n)
	}

	return strings.Join(quoted, ", ")
}
