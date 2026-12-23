//go:build unix

package pluginhost

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/errors"
	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

type testField struct {
	name, json, message string
	number              bool
	repeated            bool
}

func testDescriptor(name string, fields ...testField) *descriptorpb.DescriptorProto {
	d := &descriptorpb.DescriptorProto{Name: proto.String(name)}

	for i, f := range fields {
		p := &descriptorpb.FieldDescriptorProto{
			Name: proto.String(f.name), Number: proto.Int32(int32(i + 1)),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		}
		if f.json != "" {
			p.JsonName = proto.String(f.json)
		}

		if f.number {
			p.Type = descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()
		}

		if f.repeated {
			p.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()
		}

		if f.message != "" {
			p.Type = descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum()
			p.TypeName = proto.String(f.message)
		}

		d.Field = append(d.Field, p)
	}

	return d
}

func testMapEntry(name, value string) *descriptorpb.DescriptorProto {
	d := testDescriptor(name, testField{name: "key"}, testField{name: "value", message: value})
	d.Options = &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)}

	return d
}

// typedReadSchema is a plugin's config message with one field per shape a
// config key can fill (spec 0233).
func typedReadSchema(t *testing.T) *pluginv1.ConfigSchema {
	t.Helper()

	profile := testDescriptor("Profile",
		testField{name: "name"}, testField{name: "base_url"}, testField{name: "retries", number: true},
		testField{name: "labels", repeated: true},
		testField{name: "mirrors", message: ".test.Test.Profile.MirrorsEntry", repeated: true},
	)
	profile.NestedType = []*descriptorpb.DescriptorProto{testMapEntry("MirrorsEntry", ".test.Test.Mirror")}

	nested := []*descriptorpb.DescriptorProto{
		profile,
		testDescriptor("Mirror", testField{name: "url"}),
		testMapEntry("MirrorsEntry", ".test.Test.Mirror"),
		testDescriptor("Secretive", testField{name: "name"}, testField{name: "auth", message: ".test.Test.Token"}),
		testDescriptor("Token", testField{name: "value"}),
		testMapEntry("TokensEntry", ".test.Test.Token"),
		testDescriptor("Renamed", testField{name: "url", json: "endpoint"}),
		testDescriptor("Dotted", testField{name: "url", json: "a.b"}),
		testDescriptor("Marked", testField{name: "url", json: "a[]"}),
		testDescriptor("Loop", testField{name: "name"}, testField{name: "loops", message: ".test.Test.Loop", repeated: true}),
	}

	top := testDescriptor("Top",
		testField{name: "one", message: ".test.Test.Profile"},
		testField{name: "list", message: ".test.Test.Profile", repeated: true},
		testField{name: "mirrors", message: ".test.Test.MirrorsEntry", repeated: true},
		testField{name: "tokens", message: ".test.Test.TokensEntry", repeated: true},
		testField{name: "secretives", message: ".test.Test.Secretive", repeated: true},
		testField{name: "renamed", message: ".test.Test.Renamed"},
		testField{name: "dotted", message: ".test.Test.Dotted"},
		testField{name: "marked", message: ".test.Test.Marked", repeated: true},
		testField{name: "loops", message: ".test.Test.Loop", repeated: true},
		testField{name: "level"},
	)

	return schemaOf(dynamicpb.NewMessage(testMessageWith(t, nil, nested, top.GetField()...)))
}

func typedReadDescribe(t *testing.T, key, field string) *pluginv1.DescribeResponse {
	t.Helper()

	return &pluginv1.DescribeResponse{Config: typedReadSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: key, Field: field}}}
}

// readTyped trusts and runs a plugin whose one config key fills field, and
// returns the payload as JSON.
func readTyped(t *testing.T, h *Host, key, field string) (string, error) {
	t.Helper()

	desc := typedReadDescribe(t, key, field)

	approved, _, err := plugin.ConfigPaths("noddy", desc)
	require.NoError(t, err, "trust approves it")

	raw, err := h.checkedPayload(t.Context(), io.Discard, "noddy", desc, Record{ApprovedKeys: approved})
	if err != nil {
		assert.Empty(t, raw)

		return "", err
	}

	md, err := plugin.ConfigMessage(desc)
	require.NoError(t, err)

	msg := dynamicpb.NewMessage(md)
	require.NoError(t, proto.Unmarshal(raw, msg))

	out, err := protojson.Marshal(msg)
	require.NoError(t, err)

	return string(out), nil
}

func exactPayloadHost(t *testing.T, settings string) *Host {
	t.Helper()

	return payloadHost(t, settings, config.WithCaseSensitiveKeys())
}

func TestConfigPaths_NameEveryPathAKeyReads(t *testing.T) {
	t.Parallel()

	for field, want := range map[string][]string{
		"level":    {"forge.x"},
		"one":      {"forge.x.name", "forge.x.base_url", "forge.x.retries", "forge.x.labels", "forge.x.mirrors.*.url"},
		"list":     {"forge.x[].name", "forge.x[].base_url", "forge.x[].retries", "forge.x[].labels", "forge.x[].mirrors.*.url"},
		"one.name": {"forge.x"},
		"mirrors":  {"forge.x.*.url"},
		"renamed":  {"forge.x.url", "forge.x.endpoint"},
	} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()

			desc := typedReadDescribe(t, "forge.x", field)

			got, _, err := plugin.ConfigPaths("noddy", desc)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestConfigPaths_RefuseWhatCannotBeApproved(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		key, field, want string
		is               error
	}{
		"a credential in a list entry": {"forge.x", "secretives", "forge.x[].auth.value", ErrConfigRefused},
		"a list called auth":           {"forge.auth", "list", "host credential", ErrConfigRefused},
		"a message that holds itself":  {"forge.x", "loops", "read whole", ErrPluginDefinition},
		"a dotted JSON name":           {"forge.x", "dotted", "a.b", ErrPluginDefinition},
		"a JSON name like a path":      {"forge.x", "marked", "a[]", ErrPluginDefinition},
		"a key like a list":            {"forge.x[]", "one", "forge.x[]", ErrPluginDefinition},
		"a key like a map":             {"forge.*", "one", "forge.*", ErrPluginDefinition},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			desc := typedReadDescribe(t, tc.key, tc.field)

			err := checkAtTrust(desc)
			require.ErrorIs(t, err, tc.is, "trust refuses it")
			require.ErrorContains(t, err, tc.want)

			_, err = payloadHost(t, "").checkedPayload(t.Context(), io.Discard, "noddy", desc, Record{ApprovedKeys: []string{tc.key}})
			require.ErrorIs(t, err, tc.is, "and so does a run")
		})
	}
}

// Spec 0233 D1 and D2: only declared fields cross, from a section, from each
// entry of a list and from each entry of a map.
func TestPayload_ReadsOnlyDeclaredFields(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ key, field, config, want string }{
		"a real forge section": {
			"github", "one", "github:\n  base_url: https://x.test\n  owner: me\n  auth:\n    env: GITHUB_TOKEN\n    value: s3cret\n",
			`{"one":{"baseUrl":"https://x.test"}}`,
		},
		"a list, in order, with an empty entry": {
			"forge.x", "list", "forge:\n  x:\n    - {name: b, auth: {value: s3cret}}\n    - {token: s3cret}\n    - {name: a, retries: 2, labels: [p, q]}\n",
			`{"list":[{"name":"b"},{},{"name":"a","retries":2,"labels":["p","q"]}]}`,
		},
		"a map": {
			"forge.x", "mirrors", "forge:\n  x:\n    eu: {url: https://eu.test, password: s3cret}\n    us: {password: s3cret}\n",
			`{"mirrors":{"eu":{"url":"https://eu.test"},"us":{}}}`,
		},
		"a map inside a list entry": {
			"forge.x", "list", "forge:\n  x:\n    - mirrors:\n        eu: {url: https://eu.test, password: s3cret}\n",
			`{"list":[{"mirrors":{"eu":{"url":"https://eu.test"}}}]}`,
		},
		"a JSON name in an entry": {
			"forge.x", "list", "forge:\n  x:\n    - {baseUrl: https://x.test}\n",
			`{"list":[{"baseUrl":"https://x.test"}]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for mode, h := range map[string]*Host{"folded": payloadHost(t, tc.config), "exact": exactPayloadHost(t, tc.config)} {
				got, err := readTyped(t, h, tc.key, tc.field)
				require.NoError(t, err, mode)
				assert.JSONEq(t, tc.want, got, mode)
				assert.NotContains(t, got, "s3cret", mode)
			}
		})
	}
}

func TestPayload_EntryNamesFollowTheKeyCase(t *testing.T) {
	t.Parallel()

	const settings = "forge:\n  x:\n    EU: {URL: https://eu.test}\n"

	got, err := readTyped(t, payloadHost(t, settings), "forge.x", "mirrors")
	require.NoError(t, err)
	assert.JSONEq(t, `{"mirrors":{"eu":{"url":"https://eu.test"}}}`, got)

	got, err = readTyped(t, exactPayloadHost(t, settings), "forge.x", "mirrors")
	require.NoError(t, err)
	assert.JSONEq(t, `{"mirrors":{"EU":{}}}`, got, "a name spelt otherwise is another key, so it is left out")
}

func TestPayload_RefusesAnEntryItCannotRead(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ field, config, want string }{
		"a plain value for a section":  {"one", "forge: {x: s3cret}\n", "forge.x"},
		"a section for a plain value":  {"level", "forge: {x: {a: s3cret}}\n", "forge.x"},
		"a section for a list":         {"list", "forge: {x: {a: s3cret}}\n", "forge.x"},
		"a list for a map":             {"mirrors", "forge: {x: [s3cret]}\n", "forge.x"},
		"a plain entry in a list":      {"list", "forge: {x: [{name: a}, s3cret]}\n", "forge.x[1]"},
		"a null entry in a list":       {"list", "forge: {x: [null]}\n", "forge.x[0]"},
		"a plain entry in a map":       {"mirrors", "forge: {x: {eu: s3cret}}\n", "forge.x.eu"},
		"a value that does not fit":    {"list", "forge: {x: [{retries: s3cret}]}\n", "forge.x[0].retries"},
		"a value that misfits a field": {"one", "forge: {x: {retries: s3cret}}\n", "forge.x.retries"},
		"both names of a field":        {"list", "forge: {x: [{base_url: s3cret, baseUrl: b}]}\n", "both set the field base_url"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for mode, h := range map[string]*Host{"folded": payloadHost(t, tc.config), "exact": exactPayloadHost(t, tc.config)} {
				_, err := readTyped(t, h, "forge.x", tc.field)
				require.ErrorIs(t, err, ErrConfigRefused, mode)
				require.ErrorContains(t, err, tc.want, mode)
				require.NotContains(t, err.Error(), "s3cret", mode)
			}
		})
	}
}

// Spec 0233 D3: an entry's own name is part of the path, and only a run knows
// it.
func TestPayload_RefusesAMapEntryNamedLikeACredential(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ key, field, config, want string }{
		"auth":                {"github", "tokens", "github:\n  auth: {value: s3cret}\n", "github.auth.value"},
		"any case":            {"github", "tokens", "github:\n  Auth: {value: s3cret}\n", ".value"},
		"nothing read":        {"github", "tokens", "github:\n  auth: {env: s3cret}\n", "github.auth.value"},
		"a dotted name":       {"forge.x", "tokens", "forge:\n  x:\n    team.auth: {value: s3cret}\n", "forge.x.team.auth.value"},
		"inside a list entry": {"forge.x", "list", "forge:\n  x:\n    - mirrors:\n        keychain: {url: s3cret}\n", "mirrors.keychain.url"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for mode, h := range map[string]*Host{"folded": payloadHost(t, tc.config), "exact": exactPayloadHost(t, tc.config)} {
				_, err := readTyped(t, h, tc.key, tc.field)
				require.ErrorIs(t, err, ErrConfigRefused, mode)
				require.ErrorContains(t, err, tc.want, mode)
				require.ErrorContains(t, err, "host credential", mode)
				require.Contains(t, errors.FlattenHints(err), "Rename the entry", mode)
				require.NotContains(t, err.Error(), "s3cret", mode)
			}
		})
	}
}

// Spec 0233 D5: approving one path of a section approves no other.
func TestPayload_RefusesAPathTheRecordDoesNotHold(t *testing.T) {
	t.Parallel()

	desc := typedReadDescribe(t, "forge.x", "mirrors")
	h := payloadHost(t, "forge:\n  x:\n    eu: {url: https://eu.test}\n")

	for _, approved := range [][]string{nil, {"forge.x"}, {"forge.x[].url"}, {"forge.x.url"}, {"forge.x.*.name"}} {
		_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", desc, Record{ApprovedKeys: approved})
		require.ErrorIs(t, err, ErrConfigRefused)
		require.ErrorContains(t, err, "forge.x.*.url is not approved for noddy")
	}

	_, err := payloadHost(t, "other: 1\n").checkedPayload(t.Context(), io.Discard, "noddy", desc, Record{})
	require.NoError(t, err, "a key that is not set is not checked")
}
