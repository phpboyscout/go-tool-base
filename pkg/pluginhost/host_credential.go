package pluginhost

import (
	"slices"
	"strings"

	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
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

// refuseHostCredentials refuses a config key that reads a path gtb keeps a
// credential at, under any name its fields can be read by (spec 0223 D80).
func refuseHostCredentials(name string, desc *pluginv1.DescribeResponse) error {
	_, read, err := plugin.ConfigPaths(name, desc)
	if err != nil {
		return errors.Wrapf(ErrPluginDefinition, "%s: %v", name, err)
	}

	for _, path := range read {
		if !ownKey(name, path) && isHostCredential(strings.ReplaceAll(path, listMark, "")) {
			return askAsSecret(errors.Wrapf(ErrConfigRefused, "%s would read the host credential %s", name, path))
		}
	}

	return nil
}

// credentialBelow is the first path a field of md is read at, below at, that
// names a host credential. The definition check has refused a message that
// holds itself, so this ends.
func credentialBelow(md protoreflect.MessageDescriptor, at string) string {
	fields := md.Fields()

	for i := range fields.Len() {
		f := fields.Get(i)

		for _, n := range plugin.FieldNames(f) {
			path := joinKey(at, n)

			sub := entryMessage(f)
			if sub == nil {
				if isHostCredential(path) {
					return path
				}

				continue
			}

			if f.IsMap() {
				path += mapMark
			}

			if found := credentialBelow(sub, path); found != "" {
				return found
			}
		}
	}

	return ""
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
