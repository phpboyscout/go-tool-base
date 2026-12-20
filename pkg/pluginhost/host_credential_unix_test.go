//go:build unix

package pluginhost

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"

	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// Spec 0223 D35, 2026-12-17: a config key that names a host credential is
// refused, at trust and at run, so a credential crosses only as a secret the
// plugin asks for.
func TestPayload_RefusesAConfigKeyNamingAHostCredential(t *testing.T) {
	t.Parallel()

	schema := schemaOf(&pluginv1.FlagValue{})

	for _, key := range []string{
		"github.auth.value", "GitLab.Auth.Env", "github.auth.value.extra",
		"claude.api.key", "openai.API.env", "gemini.api.keychain",
		"github.ssh.key.passphrase", "github.ssh.key.keychain",
		"bitbucket.app_password", "bitbucket.app_password.env", "Bitbucket.Keychain",
		"config.sources.team.auth.value",
	} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			desc := &pluginv1.DescribeResponse{Config: schema, ConfigKeys: []*pluginv1.ConfigKey{{Key: key, Field: "name"}}}

			_, err := payloadHost(t, "").payload("noddy", desc, Record{ApprovedKeys: []string{key}})
			require.ErrorIs(t, err, ErrConfigRefused)
			require.ErrorContains(t, err, key, "the refusal names the key")

			require.ErrorIs(t, refuseConfigKeys("noddy", describedMessage(desc), desc.GetConfigKeys(), nil), ErrConfigRefused, "and trust refuses it too")
		})
	}
}

func TestPayload_AKeyNearAHostCredentialStillWorks(t *testing.T) {
	t.Parallel()

	schema := schemaOf(&pluginv1.FlagValue{})

	for _, key := range []string{"github.url", "claude.api.base_url", "github.ssh.host", "log.level", "debug", "authors.list"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			desc := &pluginv1.DescribeResponse{Config: schema, ConfigKeys: []*pluginv1.ConfigKey{{Key: key, Field: "name"}}}

			require.NoError(t, refuseConfigKeys("noddy", describedMessage(desc), desc.GetConfigKeys(), nil), "a scalar field at a key no pattern covers reads no credential")
		})
	}
}

// A key above a credential fills a field: a message is read field by field,
// and a field read whole would carry everything below the key.
func TestRefuseHostCredentials_FollowsTheFieldAKeyFills(t *testing.T) {
	t.Parallel()

	schema := credentialTestSchema(t)

	for _, tc := range []struct {
		key, field string
		refused    bool
	}{
		{"github", "forge", false},
		{"github", "forge_auth", true},
		{"github.auth", "auth", true},
		{"github", "extra", true},
		{"github.auth", "extra", true},
		{"log", "forge", false},
		{"github", "node", true},
		{"github", "renamed", true},
		{"github", "nope", false},
		{"github", "forge.url.deeper", false},
	} {
		t.Run(tc.key+"->"+tc.field, func(t *testing.T) {
			t.Parallel()

			desc := &pluginv1.DescribeResponse{Config: schema, ConfigKeys: []*pluginv1.ConfigKey{{Key: tc.key, Field: tc.field}}}

			err := refuseConfigKeys("noddy", describedMessage(desc), desc.GetConfigKeys(), nil)
			if tc.refused {
				require.ErrorIs(t, err, ErrConfigRefused)
				require.ErrorContains(t, err, tc.key)

				return
			}

			require.NoError(t, err)
		})
	}
}

// A schema the host cannot read is refused at the run, so trust still checks
// the keys by name.
func TestRefuseConfigKeys_AnUnreadableSchemaStillChecksByName(t *testing.T) {
	t.Parallel()

	desc := &pluginv1.DescribeResponse{
		Config:     &pluginv1.ConfigSchema{Message: "no.such.Message"},
		ConfigKeys: []*pluginv1.ConfigKey{{Key: "github.auth.value", Field: "name"}},
	}

	require.Nil(t, describedMessage(desc))
	require.ErrorIs(t, refuseConfigKeys("noddy", describedMessage(desc), desc.GetConfigKeys(), nil), ErrConfigRefused)
}

// credentialTestSchema is a payload message whose fields fill from config keys
// in each way a credential could be read below the key.
func credentialTestSchema(t *testing.T) *pluginv1.ConfigSchema {
	t.Helper()

	auth := &descriptorpb.DescriptorProto{
		Name: proto.String("Auth"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
		},
	}
	forge := &descriptorpb.DescriptorProto{
		Name: proto.String("Forge"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("url"), JsonName: proto.String("url"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
		},
	}
	forgeWithAuth := &descriptorpb.DescriptorProto{
		Name: proto.String("ForgeWithAuth"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("auth"), JsonName: proto.String("auth"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Test.Auth")},
		},
	}
	message := func(name, typeName string) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{Name: proto.String(name), JsonName: proto.String(name), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(typeName)}
	}

	// Node holds itself, so the reader decodes it at every depth.
	node := &descriptorpb.DescriptorProto{
		Name: proto.String("Node"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("auth"), JsonName: proto.String("auth"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Test.Node")},
			{Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
		},
	}
	// Renamed reads its credentials through the JSON name auth.
	renamed := &descriptorpb.DescriptorProto{
		Name: proto.String("Renamed"),
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("credentials"), JsonName: proto.String("auth"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Test.Auth")},
		},
	}

	entry := func(name, valueType string, typeName *string) *descriptorpb.DescriptorProto {
		return &descriptorpb.DescriptorProto{
			Name:    proto.String(name),
			Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
			Field: []*descriptorpb.FieldDescriptorProto{
				{Name: proto.String("key"), JsonName: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
				{Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_Type(descriptorpb.FieldDescriptorProto_Type_value[valueType]).Enum(), TypeName: typeName},
			},
		}
	}
	repeated := func(name, typeName string) *descriptorpb.FieldDescriptorProto {
		f := message(name, typeName)
		f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()

		return f
	}

	md := testMessageWith(t, nil, []*descriptorpb.DescriptorProto{
		auth, forge, forgeWithAuth, node, renamed,
		entry("SectionsEntry", "TYPE_MESSAGE", proto.String(".test.Test.Auth")),
		entry("LabelsEntry", "TYPE_STRING", nil),
	},
		message("forge", ".test.Test.Forge"),
		message("forge_auth", ".test.Test.ForgeWithAuth"),
		message("auth", ".test.Test.Auth"),
		message("extra", ".google.protobuf.Struct"),
		message("node", ".test.Test.Node"),
		message("renamed", ".test.Test.Renamed"),
		repeated("sections", ".test.Test.SectionsEntry"),
		repeated("labels", ".test.Test.LabelsEntry"),
		repeated("auths", ".test.Test.Auth"),
	)

	return schemaOf(dynamicpb.NewMessage(md))
}

func TestHostCredentialPatterns_MatchInAnyCase(t *testing.T) {
	t.Parallel()

	require.True(t, isHostCredential("GitHub.AUTH.Value"))
	require.True(t, isHostCredential("OpenAI.Api.KeyChain"))
	require.True(t, isHostCredential("config.Sources.team.Auth.value"))
	require.False(t, isHostCredential("auth.value"), "a credential name needs a section above it")
	require.False(t, isHostCredential("github.authors.list"))
}

// Bitbucket's app password and keychain pointer sit outside the ladder's
// auth section (credentialposture.DualCredential).
func TestHostCredentialPatterns_CoverTheDualCredential(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"bitbucket.app_password", "bitbucket.app_password.env", "Bitbucket.Keychain"} {
		require.True(t, isHostCredential(key), key)
	}

	require.False(t, isHostCredential("bitbucket.username"), "a username is not a secret")
}

// The run builds the payload from a fresh Describe, which may name a different
// field than trust saw, so the run follows the field itself.
func TestPayload_RefusesAKeyWhoseFieldWouldReadAHostCredential(t *testing.T) {
	t.Parallel()

	const forgeAuth = "github:\n  auth:\n    value: s3cret\n"

	// Each config fits its field, so only the credential check can refuse it.
	for name, tc := range map[string]struct{ key, field, config string }{
		"forge_auth":         {"github", "forge_auth", forgeAuth},
		"extra":              {"github", "extra", forgeAuth},
		"node":               {"github", "node", forgeAuth},
		"renamed":            {"github", "renamed", forgeAuth},
		"a map of messages":  {"github", "sections", forgeAuth},
		"a list of messages": {"github", "auths", "github:\n  - value: s3cret\n"},
		"a map of strings":   {"log", "labels", "log:\n  level: s3cret\n"},
		"a config source read whole": {
			"config.sources.team", "extra",
			"config:\n  sources:\n    team:\n      kind: vault\n      auth:\n        value: s3cret\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			desc := &pluginv1.DescribeResponse{Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: tc.key, Field: tc.field}}}

			require.ErrorIs(t, refuseConfigKeys("noddy", describedMessage(desc), desc.GetConfigKeys(), nil), ErrConfigRefused, "trust refuses it")

			out, err := payloadHost(t, tc.config).payload("noddy", desc, Record{ApprovedKeys: []string{tc.key}})
			require.ErrorIs(t, err, ErrConfigRefused)
			require.ErrorContains(t, err, "host credential")
			require.NotContains(t, err.Error(), "is a host credential", "the key is not one; the field reads it whole")
			require.NotContains(t, string(out), "s3cret")
		})
	}

	desc := &pluginv1.DescribeResponse{Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "github", Field: "forge"}}}

	out, err := payloadHost(t, "github:\n  url: https://github.example\n").payload("noddy", desc, Record{ApprovedKeys: []string{"github"}})
	require.NoError(t, err, "a message with no field below a credential is read")
	require.Contains(t, string(out), "github.example")
}

// The plugin's own section holds no host credential, and its secrets are
// checked on their own (D35, D63).
func TestPayload_ReadsThePluginsOwnSectionWhole(t *testing.T) {
	t.Parallel()

	desc := &pluginv1.DescribeResponse{Config: credentialTestSchema(t), ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.noddy.extra", Field: "extra"}}}

	require.NoError(t, refuseCredentialReads("noddy", describedMessage(desc), desc.GetConfigKeys()))
}
