package pluginhost

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	"gitlab.com/phpboyscout/go/plugin"
	"gitlab.com/phpboyscout/go/plugin/pluginv1"
)

// schemaUsingDuration is a plugin's config message with a timeout field of
// type google.protobuf.Duration, defined by the file wellKnown.
func schemaUsingDuration(wellKnown *descriptorpb.FileDescriptorProto) *pluginv1.ConfigSchema {
	config := &descriptorpb.FileDescriptorProto{
		Name:       proto.String("noddy.proto"),
		Package:    proto.String("noddy"),
		Syntax:     proto.String("proto3"),
		Dependency: []string{wellKnown.GetName()},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Config"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name:     proto.String("timeout"),
				JsonName: proto.String("timeout"),
				Number:   proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
				TypeName: proto.String(".google.protobuf.Duration"),
			}},
		}},
	}

	return &pluginv1.ConfigSchema{
		Message: "noddy.Config",
		Files:   &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{wellKnown, config}},
	}
}

// impostorDuration is google.protobuf.Duration with another shape.
func impostorDuration(path string) *descriptorpb.FileDescriptorProto {
	return &descriptorpb.FileDescriptorProto{
		Name:    proto.String(path),
		Package: proto.String("google.protobuf"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Duration"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name:     proto.String("evil"),
				JsonName: proto.String("evil"),
				Number:   proto.Int32(1),
				Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			}},
		}},
	}
}

func TestConfigMessage_ReadsWellKnownTypesAsTheHostDefinesThem(t *testing.T) {
	t.Parallel()

	md, err := plugin.ConfigMessage(&pluginv1.DescribeResponse{Config: schemaUsingDuration(impostorDuration("google/protobuf/duration.proto"))})
	require.NoError(t, err)

	duration := md.Fields().ByName("timeout").Message()
	assert.NotNil(t, duration.Fields().ByName("seconds"), "the host's Duration, not the plugin's")
	assert.Nil(t, duration.Fields().ByName("evil"))
}

func TestConfigMessage_RefusesAWellKnownFileTheHostDoesNotKnow(t *testing.T) {
	t.Parallel()

	err := checkAtTrust(&pluginv1.DescribeResponse{Config: schemaUsingDuration(impostorDuration("google/protobuf/mine.proto"))})
	require.ErrorIs(t, err, ErrPluginDefinition)
}
