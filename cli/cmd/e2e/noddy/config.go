package main

import (
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

var configMessage = describeConfig()

// newConfig is an empty noddy config message. A real plugin generates its own
// from a .proto file.
func newConfig() *dynamicpb.Message { return dynamicpb.NewMessage(configMessage) }

func describeConfig() protoreflect.MessageDescriptor {
	const kettle = ".noddy.Kettle"

	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name: proto.String("noddy.proto"), Package: proto.String("noddy"), Syntax: proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			message("Config", text("name"), list(text("values")), holds("main", kettle), list(holds("spares", kettle))),
			message("Kettle", text("name"), text("url")),
		},
	}, nil)
	if err != nil {
		panic(err)
	}

	return file.Messages().ByName("Config")
}

func message(name string, fields ...*descriptorpb.FieldDescriptorProto) *descriptorpb.DescriptorProto {
	var number int32

	for _, f := range fields {
		number++
		f.Number = proto.Int32(number)
	}

	return &descriptorpb.DescriptorProto{Name: proto.String(name), Field: fields}
}

func text(name string) *descriptorpb.FieldDescriptorProto {
	return &descriptorpb.FieldDescriptorProto{
		Name:  proto.String(name),
		Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
		Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
	}
}

func holds(name, typeName string) *descriptorpb.FieldDescriptorProto {
	f := text(name)
	f.Type = descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum()
	f.TypeName = proto.String(typeName)

	return f
}

func list(f *descriptorpb.FieldDescriptorProto) *descriptorpb.FieldDescriptorProto {
	f.Label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum()

	return f
}
