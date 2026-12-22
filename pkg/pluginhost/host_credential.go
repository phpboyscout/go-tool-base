package pluginhost

import (
	"slices"
	"strings"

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
