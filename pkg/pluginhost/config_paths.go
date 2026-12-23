package pluginhost

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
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

func askAsSecret(err error) error {
	return errors.WithHint(err, "a credential reaches a plugin only as a secret it asks for, under its own plugins section")
}

func ownKey(name, key string) bool {
	return covers(strings.ToLower(pluginPrefix(name)), strings.ToLower(key))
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

		if path := credentialBelow(md, below.key); path != "" {
			return nil, errors.WithHintf(errors.Newf("the entry %s would read the host credential %s", below.shown, path),
				"Rename the entry %s.", below.shown)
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
