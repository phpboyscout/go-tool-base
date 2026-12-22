package pluginhost

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// The marks an approved path uses for each entry of a list and of a map
// (spec 0233 D5).
const (
	listMark = "[]"
	mapMark  = ".*"
)

// configKeyPaths is every config path keys read, which is what trusting the
// plugin approves. A path that cannot be approved is refused (spec 0233
// D3-D5). A key in the plugin's own section, or one whose field is unknown, is
// its own path.
func configKeyPaths(name string, md protoreflect.MessageDescriptor, keys []*pluginv1.ConfigKey) ([]string, error) {
	paths := make([]string, 0, len(keys))

	for _, k := range keys {
		if hasPathMark(k.GetKey()) {
			return nil, errors.Wrapf(ErrConfigRefused, "%s's config key %s holds a character approved paths use", name, k.GetKey())
		}

		read, err := keyPaths(name, md, k)
		if err != nil {
			return nil, err
		}

		for _, path := range read {
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}

	return paths, nil
}

func keyPaths(name string, md protoreflect.MessageDescriptor, k *pluginv1.ConfigKey) ([]string, error) {
	if ownKey(name, k.GetKey()) {
		return []string{k.GetKey()}, nil
	}

	if isHostCredential(k.GetKey()) {
		return nil, askAsSecret(errors.Wrapf(ErrConfigRefused, "%s's config key %s is a host credential", name, k.GetKey()))
	}

	f := fieldAt(md, k.GetField())
	if f == nil {
		return []string{k.GetKey()}, nil
	}

	paths, err := fieldPaths(f, k.GetKey(), map[protoreflect.FullName]bool{})
	if err != nil {
		return nil, askAsSecret(errors.Wrapf(ErrConfigRefused, "%s's config key %s %v", name, k.GetKey(), err))
	}

	return paths, nil
}

func askAsSecret(err error) error {
	return errors.WithHint(err, "a credential reaches a plugin only as a secret it asks for, under its own plugins section")
}

func ownKey(name, key string) bool {
	return covers(strings.ToLower(pluginPrefix(name)), strings.ToLower(key))
}

func hasPathMark(name string) bool { return strings.ContainsAny(name, "*[]") }

// fieldPaths is every path f reads at at. A message already being followed
// holds itself, so it has no end to its paths.
func fieldPaths(f protoreflect.FieldDescriptor, at string, seen map[protoreflect.FullName]bool) ([]string, error) {
	md := entryMessage(f)

	switch {
	case f.Message() == nil:
		if isHostCredential(strings.ReplaceAll(at, listMark, "")) {
			return nil, errors.Newf("would read the host credential %s", at)
		}

		return []string{at}, nil
	case md == nil || isWellKnown(md) || seen[md.FullName()]:
		return nil, errors.Newf("fills a field read whole at %s, which could carry a host credential", at)
	case f.IsMap():
		at += mapMark
	case f.IsList():
		at += listMark
	}

	return messagePaths(md, at, seen)
}

func messagePaths(md protoreflect.MessageDescriptor, at string, seen map[protoreflect.FullName]bool) ([]string, error) {
	seen[md.FullName()] = true
	defer delete(seen, md.FullName())

	var paths []string

	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)

		for _, n := range pathNames(f) {
			if strings.Contains(n.name, ".") || hasPathMark(n.name) {
				return nil, errors.Newf("fills %s, whose field %s has a name that could be read as a path", md.FullName(), n.name)
			}

			read, err := fieldPaths(f, joinKey(at, n.name), seen)
			if err != nil {
				return nil, err
			}

			if n.listed {
				paths = append(paths, read...)
			}
		}
	}

	return paths, nil
}

type pathName struct {
	name   string
	listed bool
}

// pathNames is the names f is read by. Its JSON name is listed only when the
// plugin chose one that protobuf would not derive.
func pathNames(f protoreflect.FieldDescriptor) []pathName {
	names := []pathName{{name: string(f.Name()), listed: true}}
	if f.JSONName() != names[0].name {
		names = append(names, pathName{name: f.JSONName(), listed: f.JSONName() != derivedJSONName(names[0].name)})
	}

	return names
}

// derivedJSONName is protobuf's own JSON name for a field that sets none.
func derivedJSONName(name string) string {
	var b strings.Builder

	upper := false

	for _, c := range []byte(name) {
		if c == '_' {
			upper = true

			continue
		}

		if upper && c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}

		b.WriteByte(c)

		upper = false
	}

	return b.String()
}

// entryMessage is the message f holds, or each entry of its list or map does,
// and nil when that is a plain value.
func entryMessage(f protoreflect.FieldDescriptor) protoreflect.MessageDescriptor {
	if f.IsMap() {
		return f.MapValue().Message()
	}

	return f.Message()
}

// entryAt is a place inside a value the store returned: as an error shows it,
// and as the config key it would have, where a list adds nothing.
type entryAt struct{ shown, key string }

func (at entryAt) below(name string) entryAt {
	return entryAt{shown: joinKey(at.shown, name), key: joinKey(at.key, name)}
}

// declared is the part of value that f declares. The store has no key for
// anything inside a list, so each declared field is looked up in the entry and
// a new value built from what is found. Nothing is copied and then filtered
// (spec 0233 D2).
func (r configReader) declared(f protoreflect.FieldDescriptor, value any, at entryAt) (any, error) {
	md := entryMessage(f)

	switch {
	case md == nil:
		return value, fits(f, value, at)
	case f.IsMap():
		return r.declaredMap(md, value, at)
	case f.IsList():
		return r.declaredList(md, value, at)
	default:
		return r.entry(md, value, at)
	}
}

func (r configReader) declaredList(md protoreflect.MessageDescriptor, value any, at entryAt) (any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, errors.Newf("%s is not a list", at.shown)
	}

	out := make([]any, len(items))

	for i, item := range items {
		read, err := r.entry(md, item, entryAt{shown: fmt.Sprintf("%s[%d]", at.shown, i), key: at.key})
		if err != nil {
			return nil, err
		}

		out[i] = read
	}

	return out, nil
}

// declaredMap refuses an entry whose own name makes a declared field's path a
// host credential's, which trust could not know (spec 0233 D3).
func (r configReader) declaredMap(md protoreflect.MessageDescriptor, value any, at entryAt) (any, error) {
	entries, ok := value.(map[string]any)
	if !ok {
		return nil, errors.Newf("%s is not a section", at.shown)
	}

	out := make(map[string]any, len(entries))

	for _, name := range slices.Sorted(maps.Keys(entries)) {
		below := at.below(name)

		if _, err := messagePaths(md, below.key, map[protoreflect.FullName]bool{}); err != nil {
			return nil, errors.WithHintf(errors.Newf("the entry %s %v", below.shown, err), "Rename the entry %s.", below.shown)
		}

		read, err := r.entry(md, entries[name], below)
		if err != nil {
			return nil, err
		}

		out[name] = read
	}

	return out, nil
}

func (r configReader) entry(md protoreflect.MessageDescriptor, value any, at entryAt) (any, error) {
	values, ok := value.(map[string]any)
	if !ok {
		return nil, errors.Newf("%s is not a section", at.shown)
	}

	out := map[string]any{}
	fields := md.Fields()

	for i := range fields.Len() {
		f := fields.Get(i)

		keys := r.keysOf(f, values)
		if len(keys) > 1 {
			return nil, errors.Newf("%s and %s both set the field %s", at.below(keys[0]).shown, at.below(keys[1]).shown, f.Name())
		}

		if len(keys) == 0 {
			continue
		}

		read, err := r.declared(f, values[keys[0]], at.below(keys[0]))
		if err != nil {
			return nil, err
		}

		out[string(f.Name())] = read
	}

	return out, nil
}

func (r configReader) keysOf(f protoreflect.FieldDescriptor, values map[string]any) []string {
	var keys []string

	for key := range values {
		if r.sameKey(string(f.Name()), key) || r.sameKey(f.JSONName(), key) {
			keys = append(keys, key)
		}
	}

	slices.Sort(keys)

	return keys
}

// fits refuses a plain value its field cannot hold, without protobuf's own
// error, which quotes the value.
func fits(f protoreflect.FieldDescriptor, value any, at entryAt) error {
	data, err := json.Marshal(map[string]any{string(f.Name()): value})
	if err == nil {
		err = protojson.UnmarshalOptions{AllowPartial: true}.Unmarshal(data, dynamicpb.NewMessage(f.ContainingMessage()))
	}

	if err != nil {
		return errors.Newf("the value of %s does not fit the field %s", at.shown, f.Name())
	}

	return nil
}
