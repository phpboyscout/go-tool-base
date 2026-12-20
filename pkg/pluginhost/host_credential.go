package pluginhost

import (
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/reflect/protoreflect"

	"gitlab.com/phpboyscout/go-tool-base/pkg/credentialposture"
)

// hostCredentialNames are the names gtb gives a credential: the ladder's,
// and the dual credential's password and keychain. They match below any
// section, at any depth and in any case, as a config source keeps its token at
// config.sources.<name>.auth.value (spec 0223 D35, 2026-12-17).
var hostCredentialNames = [][]string{
	{"auth", "*"},
	{"api", "key"},
	{"api", "env"},
	{"api", "keychain"},
	{"ssh", "key", "*"},
	{strings.TrimPrefix(credentialposture.DualCredential("").Password, ".")},
	{strings.TrimPrefix(credentialposture.DualCredential("").Keychain, ".")},
}

// describedMessage is the payload message desc declares, or nil when it
// declares none or one the host cannot read, which the run refuses.
func describedMessage(desc *pluginv1.DescribeResponse) protoreflect.MessageDescriptor {
	if desc.GetConfig().GetMessage() == "" {
		return nil
	}

	md, err := payloadDescriptor(desc.GetConfig())
	if err != nil {
		return nil
	}

	return md
}

// refuseCredentialReads refuses a config key outside the plugin's own section
// that is at or below a host credential, or, where md is known, one whose
// field would read one. A message field is followed field by field. A field
// read whole is refused, since a credential may sit at any depth below the key.
func refuseCredentialReads(name string, md protoreflect.MessageDescriptor, keys []*pluginv1.ConfigKey) error {
	own := strings.ToLower(pluginPrefix(name))

	for _, k := range keys {
		if key := strings.ToLower(k.GetKey()); key == own || strings.HasPrefix(key, own+".") {
			continue
		}

		read := ""
		if isHostCredential(k.GetKey()) {
			read = k.GetKey()
		} else if f := fieldAt(md, k.GetField()); f != nil {
			read = credentialRead(f, strings.ToLower(k.GetKey()), map[protoreflect.FullName]bool{})
		}

		if read == "" {
			continue
		}

		err := errors.Wrapf(ErrConfigRefused, "%s's config key %s would read the host credential %s", name, k.GetKey(), read)

		switch {
		case isHostCredential(k.GetKey()):
			err = errors.Wrapf(ErrConfigRefused, "%s's config key %s is a host credential", name, k.GetKey())
		case strings.EqualFold(read, k.GetKey()):
			err = errors.Wrapf(ErrConfigRefused, "%s's config key %s fills a field read whole, which could carry a host credential", name, k.GetKey())
		}

		return errors.WithHint(err, "a credential reaches a plugin only as a secret it asks for, under its own plugins section")
	}

	return nil
}

// credentialRead is the first path below at that f would read and that is
// or holds a host credential, or "". A message already being followed is
// recursive, and the reader decodes it at every depth, so it counts as read
// whole.
func credentialRead(f protoreflect.FieldDescriptor, at string, seen map[protoreflect.FullName]bool) string {
	switch {
	case f.Message() == nil:
		if isHostCredential(at) {
			return at
		}
	case fieldReadsWhole(f) || seen[f.Message().FullName()]:
		return at
	default:
		return credentialReadBelow(f.Message(), at, seen)
	}

	return ""
}

// credentialReadBelow follows each field of md under both names the reader
// matches it by.
func credentialReadBelow(md protoreflect.MessageDescriptor, at string, seen map[protoreflect.FullName]bool) string {
	seen[md.FullName()] = true
	defer delete(seen, md.FullName())

	fields := md.Fields()
	for i := range fields.Len() {
		sub := fields.Get(i)

		for _, n := range []string{string(sub.Name()), sub.JSONName()} {
			if read := credentialRead(sub, joinKey(at, strings.ToLower(n)), seen); read != "" {
				return read
			}
		}
	}

	return ""
}

// fieldAt is the field a config key's dotted field path names in md, or nil.
func fieldAt(md protoreflect.MessageDescriptor, path string) protoreflect.FieldDescriptor {
	var f protoreflect.FieldDescriptor

	for _, n := range strings.Split(path, ".") {
		if md == nil {
			return nil
		}

		if f = fieldNamed(md, n); f == nil {
			return nil
		}

		md = f.Message()
	}

	return f
}

func isHostCredential(key string) bool {
	segs := strings.Split(key, ".")

	return slices.ContainsFunc(hostCredentialNames, func(name []string) bool {
		for owner := 1; owner+len(name) <= len(segs); owner++ {
			if segmentsMatch(name, segs[owner:owner+len(name)]) {
				return true
			}
		}

		return false
	})
}

func segmentsMatch(pattern, segs []string) bool {
	for i, p := range pattern {
		if p != "*" && !strings.EqualFold(p, segs[i]) {
			return false
		}
	}

	return true
}
