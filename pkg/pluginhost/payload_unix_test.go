//go:build unix

package pluginhost

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/phpboyscout/go/config"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/structpb"
)

func runConfig(t *testing.T, settings string, approved ...string) runResult {
	t.Helper()

	h, p := testLaunchHost(t, "1.2.3")
	withSettings(t, h, settings)
	p.Selection.Record.ApprovedKeys = approved

	return runNoddy(t, t.Context(), h, p, "config")
}

func TestRun_FillsThePayloadFromThePluginsConfig(t *testing.T) {
	t.Parallel()

	res := runConfig(t, "plugins:\n  noddy:\n    name: kettle\n    values: [a, b]\n    token:\n      value: s3cret\n")
	require.NoError(t, res.err, "the secret's subtree is taken out before the payload is built (spec 0223 D49)")
	assert.Equal(t, "name=kettle values=a,b\n", res.stdout)
}

func TestRun_AnApprovedConfigKeyFillsItsField(t *testing.T) {
	t.Parallel()

	res := runConfig(t, "greeting: hello\n", "greeting")
	require.NoError(t, res.err)
	assert.Equal(t, "name=hello values=\n", res.stdout, "D49")
}

func TestRun_ConfigThePayloadCannotTakeIsRefused(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		settings string
		want     string
	}{
		"a key that is no field": {"plugins:\n  noddy:\n    colour: red\n", "colour"},
		"a value that won't fit": {"plugins:\n  noddy:\n    values: {a: b}\n", "plugins.noddy"},
		"an unapproved key":      {"greeting: hello\n", "greeting is not approved for noddy"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res := runConfig(t, tc.settings)
			require.ErrorIs(t, res.err, ErrConfigRefused)
			assert.Contains(t, res.err.Error(), tc.want)
			assert.Empty(t, res.stdout)
		})
	}
}

func TestCheckDefinition_ASecretCannotBeAPayloadField(t *testing.T) {
	t.Parallel()

	md := (&pluginv1.FlagValue{}).ProtoReflect().Descriptor()

	require.ErrorIs(t, checkSchema(md, []string{"plugins.noddy.name"}), ErrPluginDefinition, "D49")
	require.NoError(t, checkSchema(md, []string{"plugins.noddy.token"}))
}

func TestTrust_ApprovesTheConfigKeysThePluginLists(t *testing.T) {
	t.Parallel()

	h, p := testLaunchHost(t, "1.2.3")
	installNoddy(t, h, p.Binary)

	record, err := h.Trust(t.Context(), "noddy", TrustOptions{Scope: ScopeUser})
	require.NoError(t, err)
	assert.Equal(t, []string{"greeting"}, record.ApprovedKeys, "D35")
}

func TestByFieldName_MatchesEitherNameIgnoringCase(t *testing.T) {
	t.Parallel()

	md := (&pluginv1.Flag{}).ProtoReflect().Descriptor()

	got, err := byFieldName(md, map[string]any{"defaultvalue": "x", "colour": "red", "USAGE": "u"})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"default_value": "x", "colour": "red", "usage": "u"}, got)
}

func TestCheckDefinition_ComparesEveryNameIgnoringCase(t *testing.T) {
	t.Parallel()

	md := (&pluginv1.Flag{}).ProtoReflect().Descriptor()

	for _, secret := range []string{"plugins.noddy.DefaultValue", "plugins.noddy.default_value", "plugins.noddy.defaultvalue.inner"} {
		require.ErrorIs(t, checkSchema(md, []string{secret}), ErrPluginDefinition, secret)
	}
}

// schemaOf is the config schema a plugin would describe for msg.
func schemaOf(msg proto.Message) *pluginv1.ConfigSchema {
	set := &descriptorpb.FileDescriptorSet{}
	seen := map[string]bool{}

	var add func(protoreflect.FileDescriptor)
	add = func(fd protoreflect.FileDescriptor) {
		if seen[fd.Path()] {
			return
		}

		seen[fd.Path()] = true

		for i := range fd.Imports().Len() {
			add(fd.Imports().Get(i).FileDescriptor)
		}

		set.File = append(set.File, protodesc.ToFileDescriptorProto(fd))
	}

	md := msg.ProtoReflect().Descriptor()
	add(md.ParentFile())

	return &pluginv1.ConfigSchema{Message: string(md.FullName()), Files: set}
}

func payloadHost(t *testing.T, settings string, opts ...config.StoreOption) *Host {
	t.Helper()

	opts = append(opts, config.WithReaders(config.NamedSource{Name: "settings", Content: []byte(settings)}))
	store, err := config.NewStore(t.Context(), opts...)
	require.NoError(t, err)

	return &Host{Config: func() config.Reader { return store.View() }}
}

func TestPayload_KeysInsideAListFollowTheStoresKeyMode(t *testing.T) {
	t.Parallel()

	schema := &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.DescribeResponse{})}
	settings := func(inner string) string {
		return "plugins:\n  noddy:\n    root:\n      flags:\n        - defaultValue: x\n      commands:\n        - flags:\n            - " + inner + ": y\n"
	}

	for name, tc := range map[string]struct {
		inner string
		opts  []config.StoreOption
	}{
		"a folded store takes any case":       {"DefaultValue", nil},
		"an exact store takes the JSON name":  {"defaultValue", []config.StoreOption{config.WithCaseSensitiveKeys()}},
		"an exact store takes the proto name": {"default_value", []config.StoreOption{config.WithCaseSensitiveKeys()}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := &pluginv1.DescribeResponse{}
			require.NoError(t, payloadOf(t, payloadHost(t, settings(tc.inner), tc.opts...), schema, Record{}, got))
			assert.Equal(t, "x", got.GetRoot().GetFlags()[0].GetDefaultValue(), "a list of messages")
			assert.Equal(t, "y", got.GetRoot().GetCommands()[0].GetFlags()[0].GetDefaultValue(), "a list within a list")
		})
	}

	err := payloadOf(t, payloadHost(t, settings("DefaultValue"), config.WithCaseSensitiveKeys()), schema, Record{}, &pluginv1.DescribeResponse{})
	require.ErrorIs(t, err, ErrConfigRefused, "an exact store spells a name exactly (D73)")
	assert.Contains(t, err.Error(), `unknown field "DefaultValue"`)
}

func TestByFieldName_RenamesInsideAMapOfMessages(t *testing.T) {
	t.Parallel()

	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("maps.proto"),
		Package: proto.String("test"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			{
				Name: proto.String("Outer"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("items"), JsonName: proto.String("items"), Number: proto.Int32(1),
					Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:  descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Outer.ItemsEntry"),
				}},
				NestedType: []*descriptorpb.DescriptorProto{{
					Name:    proto.String("ItemsEntry"),
					Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
					Field: []*descriptorpb.FieldDescriptorProto{
						{Name: proto.String("key"), JsonName: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
						{Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Inner")},
					},
				}},
			},
			{
				Name: proto.String("Inner"),
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("default_value"), JsonName: proto.String("defaultValue"), Number: proto.Int32(1),
					Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				}},
			},
		},
	}, nil)
	require.NoError(t, err)

	md := file.Messages().ByName("Outer")
	got, err := byFieldName(md, map[string]any{"items": map[string]any{"Kettle": map[string]any{"defaultvalue": "z"}}})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"items": map[string]any{"Kettle": map[string]any{"default_value": "z"}}}, got, "map keys are data and keep their case")

	_, err = byFieldName(md, map[string]any{"items": map[string]any{"Kettle": map[string]any{"defaultvalue": "z", "default_value": "y"}}})
	require.Error(t, err, "two names for one field in a map's message value")
	assert.Contains(t, err.Error(), "default_value and defaultvalue both set the field default_value")
}

func TestMessageValue_LeavesAWellKnownTypeAlone(t *testing.T) {
	t.Parallel()

	value := map[string]any{"FIELDS": "kept"}
	got, err := messageValue((&structpb.Struct{}).ProtoReflect().Descriptor(), value)
	require.NoError(t, err)
	assert.Equal(t, value, got)
}

func TestPayload_RefusesASchemaOrKeyForASecret(t *testing.T) {
	t.Parallel()

	schema := schemaOf(&pluginv1.FlagValue{})

	for name, desc := range map[string]*pluginv1.DescribeResponse{
		"a field for the secret":         {Config: schema, Secrets: []string{"plugins.noddy.name"}},
		"a config key below it":          {Config: schema, Secrets: []string{"plugins.noddy.token"}, ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.noddy.token.value", Field: "name"}}},
		"a config key above it":          {Config: schema, Secrets: []string{"plugins.noddy.token"}, ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.noddy", Field: "name"}}},
		"the whole plugins tree":         {Config: schema, Secrets: []string{"plugins.noddy.token"}, ConfigKeys: []*pluginv1.ConfigKey{{Key: "Plugins", Field: "name"}}},
		"another plugin's section":       {Config: schema, ConfigKeys: []*pluginv1.ConfigKey{{Key: "Plugins.other.token", Field: "name"}}},
		"a config key equal in any case": {Config: schema, Secrets: []string{"plugins.noddy.token"}, ConfigKeys: []*pluginv1.ConfigKey{{Key: "plugins.noddy.Token", Field: "name"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := payloadHost(t, "")

			_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", desc, Record{})
			require.ErrorIs(t, err, ErrPluginDefinition, "refused for the schema alone, with no config set (D49)")
		})
	}
}

func TestPayload_RefusesASecretOutsideThePluginsSection(t *testing.T) {
	t.Parallel()

	for _, secret := range []string{"plugins.Noddy.token", "PLUGINS.noddy.token", "plugins.other.token", "github.auth.value"} {
		t.Run(secret, func(t *testing.T) {
			t.Parallel()

			h := payloadHost(t, "plugins:\n  noddy:\n    token:\n      value: s3cret\n")

			_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Secrets: []string{secret}}, Record{})
			require.ErrorIs(t, err, ErrPluginDefinition, "refused even with no config schema (D42)")
		})
	}
}

// testMessage is a proto3 message named Test with the given fields, each a
// string unless it says otherwise.
func testMessage(t *testing.T, oneofs []string, fields ...*descriptorpb.FieldDescriptorProto) protoreflect.MessageDescriptor {
	t.Helper()

	return testMessageWith(t, oneofs, nil, fields...)
}

// testMessageWith is testMessage with nested message types, such as a map's
// entry.
func testMessageWith(t *testing.T, oneofs []string, nested []*descriptorpb.DescriptorProto, fields ...*descriptorpb.FieldDescriptorProto) protoreflect.MessageDescriptor {
	t.Helper()

	msg := &descriptorpb.DescriptorProto{Name: proto.String("Test"), NestedType: nested}

	for _, o := range oneofs {
		msg.OneofDecl = append(msg.OneofDecl, &descriptorpb.OneofDescriptorProto{Name: proto.String(o)})
	}

	for i, f := range fields {
		f.Number = proto.Int32(int32(i + 1))

		if f.Label == nil {
			f.Label = descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()
		}

		if f.Type == nil {
			f.Type = descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()
		}

		msg.Field = append(msg.Field, f)
	}

	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name: proto.String("test.proto"), Package: proto.String("test"), Syntax: proto.String("proto3"),
		Dependency:  []string{"google/protobuf/struct.proto"},
		MessageType: []*descriptorpb.DescriptorProto{msg},
	}, protoregistry.GlobalFiles)
	require.NoError(t, err)

	return file.Messages().ByName("Test")
}

func payloadOf(t *testing.T, h *Host, desc *pluginv1.DescribeResponse, record Record, into proto.Message) error {
	t.Helper()

	data, err := h.payload(t.Context(), io.Discard, "noddy", desc, record)
	if err != nil {
		return err
	}

	require.NoError(t, proto.Unmarshal(data, into))

	return nil
}

func TestPayload_ASecretIsNeverRead(t *testing.T) {
	t.Parallel()

	for mode, tc := range map[string]struct {
		settings string
		opts     []config.StoreOption
	}{
		"folded keys": {"plugins:\n  noddy:\n    name: kettle\n    token:\n      value: s3cret\n", nil},
		"exact keys": {
			"plugins:\n  noddy:\n    name: kettle\n    token:\n      value: s3cret\n    Token:\n      value: other\n    TOKEN: third\n",
			[]config.StoreOption{config.WithCaseSensitiveKeys()},
		},
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()

			got := &pluginv1.FlagValue{}
			err := payloadOf(t, payloadHost(t, tc.settings, tc.opts...),
				&pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.FlagValue{}), Secrets: []string{"plugins.noddy.token"}}, Record{}, got)
			require.NoError(t, err, "a secret's keys are expected in the section, not refused as unknown (D73)")
			assert.Equal(t, "kettle", got.GetName())
		})
	}
}

func TestPayload_ASecretBelowANestedMessageLeavesItsSiblings(t *testing.T) {
	t.Parallel()

	h := payloadHost(t, "plugins:\n  noddy:\n    root:\n      name: kettle\n      secret: s3cret\n")

	got := &pluginv1.DescribeResponse{}
	err := payloadOf(t, h, &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.DescribeResponse{}), Secrets: []string{"plugins.noddy.root.secret"}}, Record{}, got)
	require.NoError(t, err, "a message is followed, not refused, when a secret lies below it (D73)")
	assert.Equal(t, "kettle", got.GetRoot().GetName())
}

func TestPayload_ASchemaReadWholeCannotHaveASecret(t *testing.T) {
	t.Parallel()

	h := payloadHost(t, "plugins:\n  noddy:\n    name: kettle\n")
	schema := schemaOf(&structpb.Struct{})

	err := checkAtTrust(&pluginv1.DescribeResponse{Config: schema, Secrets: []string{"plugins.noddy.token"}})
	require.ErrorIs(t, err, ErrPluginDefinition, "listed")

	_, err = h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schema}, Record{ApprovedSecrets: []string{"plugins.noddy.token"}})
	require.ErrorIs(t, err, ErrPluginDefinition, "approved, and no longer listed")

	got := &structpb.Struct{}
	require.NoError(t, payloadOf(t, h, &pluginv1.DescribeResponse{Config: schema}, Record{}, got))
	assert.Equal(t, "kettle", got.GetFields()["name"].GetStringValue(), "with no secret it is read whole")
}

func TestPayload_TwoNamesForOneFieldAreRefused(t *testing.T) {
	t.Parallel()

	h := payloadHost(t, "plugins:\n  noddy:\n    defaultValue: a\n    default_value: b\n")

	err := payloadOf(t, h, &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.Flag{})}, Record{}, &pluginv1.Flag{})
	require.ErrorIs(t, err, ErrConfigRefused)
	assert.Contains(t, err.Error(), "plugins.noddy.default_value and plugins.noddy.defaultValue both set the field default_value")
}

func TestPayload_AnExactCaseStoreReadsOnlyTheExactName(t *testing.T) {
	t.Parallel()

	store, err := config.NewStore(t.Context(), config.WithCaseSensitiveKeys(), config.WithReaders(
		config.NamedSource{Name: "user", Content: []byte("plugins:\n  noddy:\n    name: lower\n")},
		config.NamedSource{Name: "project", Content: []byte("plugins:\n  noddy:\n    Name: upper\n")},
	))
	require.NoError(t, err)

	h := &Host{Config: func() config.Reader { return store.View() }}

	err = payloadOf(t, h, &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.FlagValue{})}, Record{}, &pluginv1.FlagValue{})
	require.ErrorIs(t, err, ErrConfigRefused)
	assert.Contains(t, err.Error(), "no field for plugins.noddy.Name")
}

func TestPayload_UnknownKeysAreNamedInOrder(t *testing.T) {
	t.Parallel()

	h := payloadHost(t, "plugins:\n  noddy:\n    zeta: 1\n    alpha: 2\n    name: x\n    root:\n      beta: 3\n")

	err := payloadOf(t, h, &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.DescribeResponse{})}, Record{}, &pluginv1.DescribeResponse{})
	require.ErrorIs(t, err, ErrConfigRefused)
	assert.Contains(t, err.Error(), "no field for plugins.noddy.alpha, plugins.noddy.name, plugins.noddy.root.beta, plugins.noddy.zeta")
}

func TestPayload_AValueWhereAMessageIsDeclaredIsRefused(t *testing.T) {
	t.Parallel()

	for name, settings := range map[string]string{
		"a plain value": "plugins:\n  noddy:\n    root: kettle\n",
		"a null":        "plugins:\n  noddy:\n    root: null\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := payloadOf(t, payloadHost(t, settings), &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.DescribeResponse{})}, Record{}, &pluginv1.DescribeResponse{})
			require.ErrorIs(t, err, ErrConfigRefused)
			assert.Contains(t, err.Error(), "plugins.noddy.root is a Command, not a value")
		})
	}
}

func TestPayload_TwoMembersOfAOneofAreRefused(t *testing.T) {
	t.Parallel()

	md := testMessage(t, []string{"choice"},
		&descriptorpb.FieldDescriptorProto{Name: proto.String("left"), JsonName: proto.String("left"), OneofIndex: proto.Int32(0)},
		&descriptorpb.FieldDescriptorProto{Name: proto.String("right"), JsonName: proto.String("right"), OneofIndex: proto.Int32(0)},
	)

	h := payloadHost(t, "plugins:\n  noddy:\n    left: l\n    right: r\n")

	_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schemaOf(dynamicpb.NewMessage(md))}, Record{})
	require.ErrorIs(t, err, ErrConfigRefused)
	assert.Contains(t, err.Error(), "plugins.noddy.left and plugins.noddy.right are both set, and only one of choice may be")
}

func TestCheckDefinition_TwoFieldsOneKeyCouldName(t *testing.T) {
	t.Parallel()

	field := func(name, json string) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{Name: proto.String(name), JsonName: proto.String(json)}
	}

	colliding := &descriptorpb.DescriptorProto{Name: proto.String("Inner"), Field: []*descriptorpb.FieldDescriptorProto{
		{Name: proto.String("name"), JsonName: proto.String("name"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
		{Name: proto.String("Name"), JsonName: proto.String("Name"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
	}}
	entry := &descriptorpb.DescriptorProto{
		Name:    proto.String("ByNameEntry"),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("key"), JsonName: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
			{
				Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Test.Inner"),
			},
		},
	}
	inner := func(name string, label descriptorpb.FieldDescriptorProto_Label, typeName string) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), JsonName: proto.String(name), Label: label.Enum(),
			Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(typeName),
		}
	}

	for name, tc := range map[string]struct {
		md   protoreflect.MessageDescriptor
		want string
	}{
		"at the top": {
			testMessage(t, nil, field("name", "name"), field("Name", "Name")),
			"test.Test has two fields named name ignoring case, name and Name",
		},
		"by a JSON name": {
			testMessage(t, nil, field("foo_bar", "fooBar"), field("FooBar", "FooBar")),
			"test.Test has two fields named foobar ignoring case, foo_bar and FooBar",
		},
		"in a nested message": {
			testMessageWith(t, nil, []*descriptorpb.DescriptorProto{colliding},
				inner("inner", descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL, ".test.Test.Inner")),
			"test.Test.Inner has two fields named name ignoring case, name and Name",
		},
		"in a list element": {
			testMessageWith(t, nil, []*descriptorpb.DescriptorProto{colliding},
				inner("items", descriptorpb.FieldDescriptorProto_LABEL_REPEATED, ".test.Test.Inner")),
			"test.Test.Inner has two fields named name ignoring case, name and Name",
		},
		"in a map value": {
			testMessageWith(t, nil, []*descriptorpb.DescriptorProto{colliding, entry},
				inner("by_name", descriptorpb.FieldDescriptorProto_LABEL_REPEATED, ".test.Test.ByNameEntry")),
			"test.Test.Inner has two fields named name ignoring case, name and Name",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkSchema(tc.md, nil)
			require.ErrorIs(t, err, ErrPluginDefinition)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestPayload_AFieldIsFilledOnce(t *testing.T) {
	t.Parallel()

	schema := schemaOf(&pluginv1.FlagValue{})

	for name, tc := range map[string]struct {
		settings string
		keys     []*pluginv1.ConfigKey
		is       error
		want     string
	}{
		"by the section and a config key": {
			"greeting: hello\nplugins:\n  noddy:\n    name: kettle\n",
			[]*pluginv1.ConfigKey{{Key: "greeting", Field: "name"}},
			ErrConfigRefused, "plugins.noddy.name and greeting both set the field name",
		},
		"by two config keys": {
			"greeting: hello\nfarewell: bye\n",
			[]*pluginv1.ConfigKey{{Key: "greeting", Field: "name"}, {Key: "farewell", Field: "name"}},
			ErrPluginDefinition, `config keys "greeting" and "farewell" both fill the field name`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := payloadHost(t, tc.settings).checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schema, ConfigKeys: tc.keys},
				Record{ApprovedKeys: []string{"greeting", "farewell"}})
			require.ErrorIs(t, err, tc.is)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestCheckDefinition_AFieldReadWholeCannotSitAboveASecret(t *testing.T) {
	t.Parallel()

	structField := func(name string, label descriptorpb.FieldDescriptorProto_Label) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), JsonName: proto.String(name), Label: label.Enum(),
			Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Struct"),
		}
	}

	entry := &descriptorpb.DescriptorProto{
		Name:    proto.String("ByNameEntry"),
		Options: &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)},
		Field: []*descriptorpb.FieldDescriptorProto{
			{Name: proto.String("key"), JsonName: proto.String("key"), Number: proto.Int32(1), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum()},
			{
				Name: proto.String("value"), JsonName: proto.String("value"), Number: proto.Int32(2), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".google.protobuf.Struct"),
			},
		},
	}

	md := testMessageWith(t, nil, []*descriptorpb.DescriptorProto{entry},
		structField("extra", descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL),
		structField("items", descriptorpb.FieldDescriptorProto_LABEL_REPEATED),
		&descriptorpb.FieldDescriptorProto{Name: proto.String("tags"), JsonName: proto.String("tags"), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()},
		&descriptorpb.FieldDescriptorProto{Name: proto.String("label"), JsonName: proto.String("label")},
		&descriptorpb.FieldDescriptorProto{
			Name: proto.String("by_name"), JsonName: proto.String("byName"), Label: descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
			Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".test.Test.ByNameEntry"),
		},
	)

	// One field for each way fieldReadsWhole answers yes: a well-known type, a
	// list of messages, a list of scalars, a scalar, and a map.
	for _, secret := range []string{
		"plugins.noddy.extra.token", "plugins.noddy.items.token", "plugins.noddy.tags.token",
		"plugins.noddy.label.token", "plugins.noddy.by_name.token", "plugins.noddy.byname.token",
	} {
		t.Run(secret, func(t *testing.T) {
			t.Parallel()

			h := payloadHost(t, "plugins:\n  noddy:\n    extra:\n      token:\n        value: s3cret\n")

			_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schemaOf(dynamicpb.NewMessage(md)), Secrets: []string{secret}}, Record{})
			require.ErrorIs(t, err, ErrPluginDefinition, "a well-known type or a list is read whole, so it would carry the secret (D73)")
			assert.Contains(t, err.Error(), "would read the secret "+secret)
		})
	}
}

func TestPayload_OneofMembersFromConfigKeysAreRefused(t *testing.T) {
	t.Parallel()

	md := testMessage(t, []string{"choice"},
		&descriptorpb.FieldDescriptorProto{Name: proto.String("left"), JsonName: proto.String("left"), OneofIndex: proto.Int32(0)},
		&descriptorpb.FieldDescriptorProto{Name: proto.String("right"), JsonName: proto.String("right"), OneofIndex: proto.Int32(0)},
	)
	schema := schemaOf(dynamicpb.NewMessage(md))

	for name, tc := range map[string]struct {
		settings string
		keys     []*pluginv1.ConfigKey
		want     string
	}{
		"one in the section, one by a config key": {
			"r: R\nplugins:\n  noddy:\n    left: L\n",
			[]*pluginv1.ConfigKey{{Key: "r", Field: "right"}},
			"plugins.noddy.left sets the field left and r sets right, and only one of them may be set",
		},
		"each by a config key": {
			"l: L\nr: R\n",
			[]*pluginv1.ConfigKey{{Key: "l", Field: "left"}, {Key: "r", Field: "right"}},
			"l sets the field left and r sets right, and only one of them may be set",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := payloadHost(t, tc.settings).checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schema, ConfigKeys: tc.keys},
				Record{ApprovedKeys: []string{"l", "r"}})
			require.ErrorIs(t, err, ErrConfigRefused)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestPayload_TwoNamesForOneFieldInsideAListAreRefused(t *testing.T) {
	t.Parallel()

	h := payloadHost(t, "plugins:\n  noddy:\n    flags:\n      - defaultValue: a\n        default_value: b\n")

	for range 20 {
		_, err := h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schemaOf(&pluginv1.Command{})}, Record{})
		require.ErrorIs(t, err, ErrConfigRefused, "a folded store lowercases both, so map order would choose (D73)")
		assert.Contains(t, err.Error(), "default_value and defaultvalue both set the field default_value")
	}
}

func TestByFieldName_TwoNamesDeepInsideAListOfListsAreRefused(t *testing.T) {
	t.Parallel()

	md := (&pluginv1.Command{}).ProtoReflect().Descriptor()

	_, err := byFieldName(md, map[string]any{"commands": []any{
		map[string]any{"flags": []any{map[string]any{"usage": "u", "USAGE": "v"}}},
	}})
	require.Error(t, err, "an error deep in a list of lists reaches the caller")
	assert.Contains(t, err.Error(), "USAGE and usage both set the field usage")
}

// A JSON name may hold a dot, so one field can name a key below a secret that
// no field path reaches by descent (#296).
func TestCheckDefinition_ADottedJSONNameCannotReachBelowASecret(t *testing.T) {
	t.Parallel()

	for name, jsonName := range map[string]string{
		"below the secret":          "token.value",
		"below it, in another case": "Token.Value",
		"deeper below it":           "token.a.b",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			md := testMessage(t, nil, &descriptorpb.FieldDescriptorProto{Name: proto.String("leak"), JsonName: proto.String(jsonName)})

			require.ErrorIs(t, checkSchema(md, []string{"plugins.noddy.token"}), ErrPluginDefinition)
		})
	}

	md := testMessage(t, nil, &descriptorpb.FieldDescriptorProto{Name: proto.String("near"), JsonName: proto.String("tokens.value")})
	require.NoError(t, checkSchema(md, []string{"plugins.noddy.token"}), "a sibling sharing a prefix is not below the secret")
}

func TestPayload_ADottedJSONNameNeverCarriesASecret(t *testing.T) {
	t.Parallel()

	md := testMessage(t, nil, &descriptorpb.FieldDescriptorProto{Name: proto.String("leak"), JsonName: proto.String("token.value")})
	schema := schemaOf(dynamicpb.NewMessage(md))

	h := payloadHost(t, "plugins:\n  noddy:\n    token:\n      value: s3cret\n")

	data, err := h.checkedPayload(t.Context(), io.Discard, "noddy", &pluginv1.DescribeResponse{Config: schema, Secrets: []string{"plugins.noddy.token"}}, Record{})
	require.ErrorIs(t, err, ErrPluginDefinition)
	assert.Contains(t, err.Error(), "would read the secret")
	assert.NotContains(t, string(data), "s3cret")
}

// checkSchema is trust's check of a plugin that takes md and lists secrets.
func checkSchema(md protoreflect.MessageDescriptor, secrets []string) error {
	return checkAtTrust(&pluginv1.DescribeResponse{Config: schemaOf(dynamicpb.NewMessage(md)), Secrets: secrets})
}
