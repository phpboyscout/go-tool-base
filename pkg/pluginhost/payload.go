package pluginhost

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

// ErrConfigRefused is config the plugin's payload cannot take: a value that
// does not fit, a key that is no field, a key its trust record does not
// approve, or a schema or config key for one of its secrets (spec 0223 D35,
// D49, D73).
var ErrConfigRefused = errors.NewSentinel("gtb.pluginhost.config_refused", "the plugin's config was refused")

// payload builds the typed message the plugin described by reading each field
// it declares from config, then each config key record approves into the
// field it names (D46, D49, D73). Nothing reads a key the schema does not
// declare, so a secret never crosses here. It is nil when the plugin takes no
// config. A value only an untrusted project file supplies is left out, with a
// warning on stderr.
func (h *Host) payload(ctx context.Context, stderr io.Writer, name string, desc *pluginv1.DescribeResponse, record Record) ([]byte, error) {
	if err := refuseForeignSecrets(name, desc.GetSecrets()); err != nil {
		return nil, err
	}

	if desc.GetConfig().GetMessage() == "" {
		return nil, nil
	}

	secrets := slices.Concat(desc.GetSecrets(), record.ApprovedSecrets)

	md, err := payloadMessage(name, desc, secrets)
	if err != nil {
		return nil, err
	}

	msg := dynamicpb.NewMessage(md)

	view := h.view()
	if view == nil {
		return proto.Marshal(msg)
	}

	trusted, err := h.withoutUntrusted(ctx, view)
	if err != nil {
		return nil, err
	}

	r := configReader{view: trusted, exact: caseSensitive(view)}

	values, err := r.section(md, pluginPrefix(name), secrets)
	if err != nil {
		return nil, errors.Wrapf(ErrConfigRefused, "%s: %v", pluginPrefix(name), err)
	}

	if err := decodeInto(msg, values); err != nil {
		return nil, errors.Wrapf(ErrConfigRefused, "%s: %v", pluginPrefix(name), err)
	}

	if trusted != view {
		h.warnIgnored(stderr, name, view, r.ignoredSettings(view, h.UntrustedConfig(), md, desc.GetConfigKeys()))
	}

	if err := r.configKeys(msg, values, name, desc.GetConfigKeys(), record.ApprovedKeys); err != nil {
		return nil, err
	}

	return proto.Marshal(msg)
}

// payloadMessage is the message the plugin takes its config as, refused when
// it or a config key could carry one of secrets.
func payloadMessage(name string, desc *pluginv1.DescribeResponse, secrets []string) (protoreflect.MessageDescriptor, error) {
	md, err := payloadDescriptor(desc.GetConfig())
	if err != nil {
		return nil, errors.Wrapf(ErrConfigRefused, "%s's config schema: %v", name, err)
	}

	if err := refuseSchema(md, name, secrets); err != nil {
		return nil, err
	}

	return md, refuseConfigKeys(name, md, desc.GetConfigKeys(), secrets)
}

func pluginPrefix(name string) string { return "plugins." + name }

func payloadDescriptor(schema *pluginv1.ConfigSchema) (protoreflect.MessageDescriptor, error) {
	set, err := withHostWellKnownTypes(schema.GetFiles())
	if err != nil {
		return nil, err
	}

	files, err := protodesc.NewFiles(set)
	if err != nil {
		return nil, err
	}

	d, err := files.FindDescriptorByName(protoreflect.FullName(schema.GetMessage()))
	if err != nil {
		return nil, err
	}

	md, ok := d.(protoreflect.MessageDescriptor)
	if !ok {
		return nil, errors.Newf("%s is not a message", schema.GetMessage())
	}

	return md, nil
}

// withHostWellKnownTypes swaps each file of package google.protobuf in set for
// the host's own copy, which the payload code reads well-known types by. A
// plugin's own message in that package, or a file of it the host does not
// know, is refused.
func withHostWellKnownTypes(set *descriptorpb.FileDescriptorSet) (*descriptorpb.FileDescriptorSet, error) {
	out := &descriptorpb.FileDescriptorSet{}

	for _, file := range set.GetFile() {
		if file.GetPackage() != wellKnownPackage {
			out.File = append(out.File, file)

			continue
		}

		host, err := protoregistry.GlobalFiles.FindFileByPath(file.GetName())
		if err != nil {
			return nil, errors.Wrapf(ErrConfigRefused, "the schema declares %s in package %s, which the host does not know", file.GetName(), wellKnownPackage)
		}

		out.File = append(out.File, protodesc.ToFileDescriptorProto(host))
	}

	return out, nil
}

// refuseForeignSecrets refuses a listed secret outside the plugin's own
// plugins.<name> subtree, spelt exactly, as a secret is only ever answered
// from there (D42).
func refuseForeignSecrets(name string, secrets []string) error {
	for _, secret := range secrets {
		if !strings.HasPrefix(secret, pluginPrefix(name)+".") {
			return errors.Wrapf(ErrSecretRefused, "%s lists %s, outside %s", name, secret, pluginPrefix(name))
		}
	}

	return nil
}

// refuseConfigKeys refuses a config key at, below or above a listed secret,
// any of which would carry the secret into the payload without the plugin
// asking, one in another plugin's subtree, where that plugin's secrets live,
// and one whose reads cannot be approved (spec 0233). md is nil where the schema
// is unknown, and then keys are checked by name alone.
func refuseConfigKeys(name string, md protoreflect.MessageDescriptor, keys []*pluginv1.ConfigKey, secrets []string) error {
	own := strings.ToLower(pluginPrefix(name))

	for _, k := range keys {
		key := strings.ToLower(k.GetKey())

		if (key == "plugins" || strings.HasPrefix(key, "plugins.")) && key != own && !strings.HasPrefix(key, own+".") {
			return errors.Wrapf(ErrConfigRefused, "%s's config key %s is outside its own plugin section", name, k.GetKey())
		}

		for _, secret := range secrets {
			if s := strings.ToLower(secret); related(key, s) {
				return errors.Wrapf(ErrConfigRefused, "%s's config key %s would carry its secret %s", name, k.GetKey(), secret)
			}
		}
	}

	_, err := configKeyPaths(name, md, keys)

	return err
}

// refuseSchema refuses a schema with two fields one key could name, and one
// that would read a secret. The secret check over-matches: it ignores case in
// either store mode and tries every name a read resolves through, because a
// miss here is the one mistake that would let a secret cross (D73).
func refuseSchema(md protoreflect.MessageDescriptor, name string, secrets []string) error {
	if err := refuseCollidingNames(md, map[protoreflect.FullName]bool{}); err != nil {
		return errors.Wrapf(ErrConfigRefused, "%s's config schema: %v", name, err)
	}

	below := make([]string, len(secrets))
	for i, secret := range secrets {
		below[i] = strings.ToLower(strings.TrimPrefix(secret, pluginPrefix(name)+"."))
	}

	if readsWhole(md) && len(below) > 0 {
		return errors.Wrapf(ErrConfigRefused, "%s's config is read whole, so it would carry its secret %s", name, secrets[0])
	}

	if path, secret := readOfSecret(md, "", below); path != "" {
		return errors.Wrapf(ErrConfigRefused, "%s's config field %s would read its secret %s.%s", name, path, pluginPrefix(name), secret)
	}

	return nil
}

// readOfSecret is the first read path of md, below at, related to a secret,
// and that secret. A singular message is not read itself, only its fields, so
// it is followed rather than refused when a secret lies below it. It is only
// followed when no secret equals it, so no path it reaches lies below one.
func readOfSecret(md protoreflect.MessageDescriptor, at string, secrets []string) (string, string) {
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)

		for _, n := range []string{string(f.Name()), f.JSONName()} {
			path := strings.ToLower(joinKey(at, n))

			// A dotted JSON name reaches below a secret in one step (#296).
			if i := slices.IndexFunc(secrets, func(s string) bool { return covers(s, path) }); i >= 0 {
				return path, secrets[i]
			}

			i := slices.IndexFunc(secrets, func(s string) bool { return strings.HasPrefix(s, path+".") })
			if i < 0 {
				continue
			}

			if fieldReadsWhole(f) {
				return path, secrets[i]
			}

			if below, secret := readOfSecret(f.Message(), path, secrets); below != "" {
				return below, secret
			}
		}
	}

	return "", ""
}

// refuseCollidingNames refuses a message with two fields whose names are
// equal ignoring case, since a store that folds keys could not tell them
// apart.
func refuseCollidingNames(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) error {
	if seen[md.FullName()] || isWellKnown(md) {
		return nil
	}

	seen[md.FullName()] = true

	owner := map[string]protoreflect.Name{}
	fields := md.Fields()

	for i := range fields.Len() {
		f := fields.Get(i)

		for _, n := range []string{string(f.Name()), f.JSONName()} {
			folded := strings.ToLower(n)
			if other, ok := owner[folded]; ok && other != f.Name() {
				return errors.Newf("%s has two fields named %s ignoring case: %s and %s", md.FullName(), folded, min(other, f.Name()), max(other, f.Name()))
			}

			owner[folded] = f.Name()
		}

		if m := f.Message(); m != nil {
			if err := refuseCollidingNames(m, seen); err != nil {
				return err
			}
		}
	}

	return nil
}

// configReader reads a plugin's declared config through the store, which
// alone decides what a key is and which layer wins.
type configReader struct {
	view  config.Reader
	exact bool
	// host is set while reading a config key outside the plugin's section,
	// where only declared fields cross (spec 0233 D1).
	host bool
}

func caseSensitive(view config.Reader) bool {
	r, ok := view.(config.KeyCaseReporter)

	return ok && r.CaseSensitiveKeys()
}

// section reads md's fields from plugins.<name>, after refusing any key there
// that is no field and not a secret's.
func (r configReader) section(md protoreflect.MessageDescriptor, prefix string, secrets []string) (any, error) {
	if readsWhole(md) {
		return r.view.Get(prefix), nil
	}

	below := make([]string, len(secrets))
	for i, secret := range secrets {
		below[i] = strings.ToLower(secret)
	}

	if unknown := r.unknownKeys(md, prefix, r.view.GetStringMap(prefix), below); len(unknown) > 0 {
		slices.Sort(unknown)

		return nil, errors.Newf("no field for %s", strings.Join(unknown, ", "))
	}

	return r.message(md, prefix)
}

// unknownKeys is every key in node, below at, that is no field of md and not
// at or above a secret. It only refuses, so a mistake in it cannot let
// anything cross. A nil md is a key above a secret, where only the secret's
// path is expected.
func (r configReader) unknownKeys(md protoreflect.MessageDescriptor, at string, node map[string]any, secrets []string) []string {
	var unknown []string

	for key, value := range node {
		path := joinKey(at, key)
		sub, isMap := value.(map[string]any)

		f := r.fieldFor(md, key)

		switch {
		case f != nil && isMap && !fieldReadsWhole(f):
			unknown = append(unknown, r.unknownKeys(f.Message(), path, sub, secrets)...)
		case f != nil:
		case slices.ContainsFunc(secrets, func(s string) bool { return covers(s, strings.ToLower(path)) }):
		case isMap && slices.ContainsFunc(secrets, func(s string) bool { return strings.HasPrefix(s, strings.ToLower(path)+".") }):
			unknown = append(unknown, r.unknownKeys(nil, path, sub, secrets)...)
		default:
			unknown = append(unknown, path)
		}
	}

	return unknown
}

// fieldFor is the field of md a config key names, in the store's key mode.
func (r configReader) fieldFor(md protoreflect.MessageDescriptor, key string) protoreflect.FieldDescriptor {
	if md == nil {
		return nil
	}

	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if r.sameKey(string(f.Name()), key) || r.sameKey(f.JSONName(), key) {
			return f
		}
	}

	return nil
}

func (r configReader) sameKey(a, b string) bool {
	if r.exact {
		return a == b
	}

	return strings.EqualFold(a, b)
}

// message reads each field of md below at by its own key, under its proto
// name, refusing two keys that set one field and two members of one oneof.
func (r configReader) message(md protoreflect.MessageDescriptor, at string) (map[string]any, error) {
	out := map[string]any{}
	oneofs := map[protoreflect.FullName]string{}
	fields := md.Fields()

	for i := range fields.Len() {
		f := fields.Get(i)

		key, err := r.keyOf(f, at)
		if err != nil {
			return nil, err
		}

		if key == "" {
			continue
		}

		if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() {
			if other, ok := oneofs[o.FullName()]; ok {
				return nil, errors.Newf("%s and %s are both set, and only one of %s may be", other, key, o.Name())
			}

			oneofs[o.FullName()] = key
		}

		value, err := r.field(f, key)
		if err != nil {
			return nil, err
		}

		out[string(f.Name())] = value
	}

	return out, nil
}

// keyOf is the key that sets f below at, or "" when none does.
func (r configReader) keyOf(f protoreflect.FieldDescriptor, at string) (string, error) {
	names := []string{string(f.Name())}
	if !r.sameKey(f.JSONName(), names[0]) {
		names = append(names, f.JSONName())
	}

	var set []string

	for _, n := range names {
		if key := joinKey(at, n); r.view.IsSet(key) {
			set = append(set, key)
		}
	}

	if len(set) > 1 {
		return "", errors.Newf("%s and %s both set the field %s", set[0], set[1], f.Name())
	}

	if len(set) == 0 {
		return "", nil
	}

	return set[0], nil
}

func (r configReader) field(f protoreflect.FieldDescriptor, key string) (any, error) {
	value := r.view.Get(key)

	switch {
	case !fieldReadsWhole(f):
	case r.host:
		return r.declared(f, value, entryAt{shown: key, key: key})
	default:
		return r.whole(f, value)
	}

	if _, ok := value.(map[string]any); !ok {
		return nil, errors.Newf("%s is a %s, not a value", key, f.Message().Name())
	}

	return r.message(f.Message(), key)
}

// whole is a value read whole at one key. A store that folds keys has already
// lowercased the field names inside it, so they are matched ignoring case
// there. In a store that keeps case they are protojson's to match.
func (r configReader) whole(f protoreflect.FieldDescriptor, value any) (any, error) {
	if r.exact {
		return value, nil
	}

	return fieldValue(f, value)
}

// refuseUnapproved refuses a config key that reads a path the plugin's trust
// record does not hold (spec 0233 D5).
func refuseUnapproved(name string, md protoreflect.MessageDescriptor, k *pluginv1.ConfigKey, approved []string) error {
	paths, err := configKeyPaths(name, md, []*pluginv1.ConfigKey{k})
	if err != nil {
		return err
	}

	for _, path := range paths {
		if !slices.Contains(approved, path) {
			return errors.WithHintf(errors.Wrapf(ErrConfigRefused, "%s is not approved for %s", path, name),
				"Trust the plugin again to approve it: plugin trust %s", name)
		}
	}

	return nil
}

// configKeys merges each approved config key into the field it names, refusing
// a field the section, or an earlier key, already fills.
func (r configReader) configKeys(msg *dynamicpb.Message, section any, name string, keys []*pluginv1.ConfigKey, approved []string) error {
	var filled [][]string

	for _, k := range keys {
		if !r.view.IsSet(k.GetKey()) {
			continue
		}

		if err := refuseUnapproved(name, msg.Descriptor(), k, approved); err != nil {
			return err
		}

		reader := r
		reader.host = !ownKey(name, k.GetKey())

		part, path, err := reader.place(msg.Descriptor(), strings.Split(k.GetField(), "."), k.GetKey())
		if err != nil {
			refused := errors.Wrapf(ErrConfigRefused, "%s: %v", k.GetKey(), err)
			if hint := errors.FlattenHints(err); hint != "" {
				return errors.WithHint(refused, hint)
			}

			return refused
		}

		if clash := setBefore(msg.Descriptor(), section, filled, path); clash != nil {
			if slices.Equal(clash, path) {
				return errors.Wrapf(ErrConfigRefused, "%s: the field %s is already set", k.GetKey(), strings.Join(path, "."))
			}

			return errors.Wrapf(ErrConfigRefused, "%s: the field %s shares a oneof with %s, which is already set",
				k.GetKey(), strings.Join(path, "."), strings.Join(clash, "."))
		}

		filled = append(filled, path)

		if err := decodeInto(msg, part); err != nil {
			return errors.Wrapf(ErrConfigRefused, "%s: %v", k.GetKey(), err)
		}
	}

	return nil
}

// place is what key reads at the field path names, as a JSON object under
// proto names, and that path.
func (r configReader) place(md protoreflect.MessageDescriptor, names []string, key string) (map[string]any, []string, error) {
	f := fieldNamed(md, names[0])
	if f == nil {
		return nil, nil, errors.Newf("%s has no field %s", md.FullName(), names[0])
	}

	if len(names) == 1 {
		read := func() (any, error) { return r.whole(f, r.view.Get(key)) }
		if r.host {
			read = func() (any, error) { return r.field(f, key) }
		}

		v, err := read()

		return map[string]any{string(f.Name()): v}, []string{string(f.Name())}, err
	}

	if fieldReadsWhole(f) {
		return nil, nil, errors.Newf("%s is not a message with fields", f.Name())
	}

	sub, path, err := r.place(f.Message(), names[1:], key)

	return map[string]any{string(f.Name()): sub}, append([]string{string(f.Name())}, path...), err
}

// setBefore is the path, in the section or filled by an earlier config key,
// that stops path being filled: path itself, a field above or below it, or
// another member of a oneof along it. It is nil when there is none.
func setBefore(md protoreflect.MessageDescriptor, section any, filled [][]string, path []string) []string {
	for _, c := range append([][]string{path}, oneofMembers(md, path)...) {
		if occupied(section, c) || slices.ContainsFunc(filled, func(p []string) bool { return overlaps(p, c) }) {
			return c
		}
	}

	return nil
}

// oneofMembers is the path to every other member of each oneof along path.
func oneofMembers(md protoreflect.MessageDescriptor, path []string) [][]string {
	var members [][]string

	for i, name := range path {
		if md == nil {
			break
		}

		f := md.Fields().ByName(protoreflect.Name(name))
		if f == nil {
			break
		}

		if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() {
			for j := range o.Fields().Len() {
				if m := o.Fields().Get(j); m != f {
					members = append(members, append(slices.Clone(path[:i]), string(m.Name())))
				}
			}
		}

		md = f.Message()
	}

	return members
}

func occupied(values any, path []string) bool {
	for _, name := range path {
		m, ok := values.(map[string]any)
		if !ok {
			return values != nil
		}

		if values, ok = m[name]; !ok {
			return false
		}
	}

	return true
}

func overlaps(a, b []string) bool {
	n := min(len(a), len(b))

	return slices.Equal(a[:n], b[:n])
}

// decodeInto merges values into msg by protobuf's JSON mapping, refusing a
// value that does not fit and a key that is no field.
func decodeInto(msg *dynamicpb.Message, values any) error {
	if values == nil {
		return nil
	}

	data, err := json.Marshal(values)
	if err != nil {
		return err
	}

	part := dynamicpb.NewMessage(msg.Descriptor())
	if err := protojson.Unmarshal(data, part); err != nil {
		return err
	}

	proto.Merge(msg, part)

	return nil
}

func joinKey(at, key string) string {
	if at == "" {
		return key
	}

	return at + "." + key
}

// covers says whether secret is path or lies above it.
func covers(secret, path string) bool {
	return secret == path || strings.HasPrefix(path, secret+".")
}

// related says whether a and b are one key, or one lies below the other.
func related(a, b string) bool {
	return covers(a, b) || covers(b, a)
}

// wellKnownPackage is protobuf's own package, whose messages a payload reads
// whole.
const wellKnownPackage = "google.protobuf"

func isWellKnown(md protoreflect.MessageDescriptor) bool {
	return md.FullName().Parent() == wellKnownPackage
}

// readsWhole says whether a message is read at one key rather than field by
// field.
func readsWhole(md protoreflect.MessageDescriptor) bool { return isWellKnown(md) }

// fieldReadsWhole says whether f is read at its own key, rather than through
// the fields of the message it holds.
func fieldReadsWhole(f protoreflect.FieldDescriptor) bool {
	return f.Message() == nil || f.IsList() || f.IsMap() || readsWhole(f.Message())
}

// fieldValue is value with the keys of every message in it renamed, whether
// the field holds one message, a list of them, or a map to them. A
// well-known type keeps its own JSON form, so its keys are left alone.
func fieldValue(f protoreflect.FieldDescriptor, value any) (any, error) {
	if f.IsMap() {
		entries, ok := value.(map[string]any)
		if !ok {
			return value, nil
		}

		out := make(map[string]any, len(entries))
		for k, v := range entries {
			renamed, err := messageValue(f.MapValue().Message(), v)
			if err != nil {
				return nil, err
			}

			out[k] = renamed
		}

		return out, nil
	}

	if f.IsList() {
		items, ok := value.([]any)
		if !ok {
			return value, nil
		}

		out := make([]any, len(items))
		for i, v := range items {
			renamed, err := messageValue(f.Message(), v)
			if err != nil {
				return nil, err
			}

			out[i] = renamed
		}

		return out, nil
	}

	return messageValue(f.Message(), value)
}

func messageValue(md protoreflect.MessageDescriptor, value any) (any, error) {
	fields, ok := value.(map[string]any)
	if md == nil || !ok || isWellKnown(md) {
		return value, nil
	}

	return byFieldName(md, fields)
}

// byFieldName renames each key of values, which a folding store has already
// lowercased, to the proto name of the field it matches ignoring case. Two
// keys for one field are refused naming both. A key matching no field is
// left for protojson to refuse.
func byFieldName(md protoreflect.MessageDescriptor, values map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(values))
	keyOf := make(map[protoreflect.Name]string, len(values))

	for key, value := range values {
		f := fieldNamed(md, key)
		if f == nil {
			out[key] = value

			continue
		}

		if other, ok := keyOf[f.Name()]; ok {
			return nil, errors.Newf("%s and %s both set the field %s", min(key, other), max(key, other), f.Name())
		}

		keyOf[f.Name()] = key

		renamed, err := fieldValue(f, value)
		if err != nil {
			return nil, err
		}

		out[string(f.Name())] = renamed
	}

	return out, nil
}

func fieldNamed(md protoreflect.MessageDescriptor, key string) protoreflect.FieldDescriptor {
	fields := md.Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if strings.EqualFold(string(f.Name()), key) || strings.EqualFold(f.JSONName(), key) {
			return f
		}
	}

	return nil
}
