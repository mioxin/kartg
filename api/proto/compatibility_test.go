package proto

import (
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/api/annotations"
	pb "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestCompatibilityRules(t *testing.T) {
	old := protodesc.ToFileDescriptorProto(File_service_proto)
	for name, mutate := range map[string]func(*descriptorpb.FileDescriptorProto){
		"field type": func(f *descriptorpb.FileDescriptorProto) {
			f.MessageType[0].Field[0].Type = descriptorpb.FieldDescriptorProto_TYPE_INT64.Enum()
		},
		"field number": func(f *descriptorpb.FileDescriptorProto) { f.MessageType[0].Field[0].Number = pb.Int32(999) },
		"enum value":   func(f *descriptorpb.FileDescriptorProto) { f.EnumType[0].Value = f.EnumType[0].Value[1:] },
		"rpc":          func(f *descriptorpb.FileDescriptorProto) { f.Service[0].Method = f.Service[0].Method[1:] },
		"http path": func(f *descriptorpb.FileDescriptorProto) {
			rule := pb.GetExtension(f.Service[0].Method[0].Options, annotations.E_Http).(*annotations.HttpRule)
			rule.Pattern = &annotations.HttpRule_Get{Get: "/changed"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			next := pb.Clone(old).(*descriptorpb.FileDescriptorProto)
			mutate(next)
			require.Error(t, checkCompatibility(old, next))
		})
	}
	next := pb.Clone(old).(*descriptorpb.FileDescriptorProto)
	next.MessageType[0].Field = append(next.MessageType[0].Field, &descriptorpb.FieldDescriptorProto{Name: pb.String("new_field"), Number: pb.Int32(999)})
	require.NoError(t, checkCompatibility(old, next))
}

// TestAPICompatibility checks the descriptor from the base commit against
// the actual generated service bindings. Local tests need no Git history.
func TestAPICompatibility(t *testing.T) {
	path := os.Getenv("KARTG_BASE_DESCRIPTOR")
	if path == "" {
		t.Skip("use scripts/check-api-compatibility.sh BASE_SHA")
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, pb.Unmarshal(data, &set))
	require.Len(t, set.File, 1)
	require.NoError(t, checkCompatibility(set.File[0], protodesc.ToFileDescriptorProto(File_service_proto)))
}

func checkCompatibility(old, next *descriptorpb.FileDescriptorProto) error {
	current := apiContract(next)
	for key, want := range apiContract(old) {
		got, found := current[key]
		if !found {
			return fmt.Errorf("removed %s", key)
		}
		if got != want {
			return fmt.Errorf("changed %s: %s -> %s", key, want, got)
		}
	}
	return nil
}

// Compare existing entries only, so adding RPCs, fields or HTTP bindings is safe.
func apiContract(file *descriptorpb.FileDescriptorProto) map[string]string {
	entries := map[string]string{"package": file.GetPackage()}
	for _, enum := range file.EnumType {
		for _, value := range enum.Value {
			entries["enum "+enum.GetName()+"."+value.GetName()] = fmt.Sprint(value.GetNumber())
		}
	}
	for _, message := range file.MessageType {
		entries["message "+message.GetName()] = ""
		for _, field := range message.Field {
			entries["field "+message.GetName()+"."+field.GetName()] = fmt.Sprintf(
				"%d %s %s %s json=%s optional=%t", field.GetNumber(), field.GetLabel(),
				field.GetType(), field.GetTypeName(), field.GetJsonName(), field.GetProto3Optional(),
			)
		}
	}
	for _, service := range file.Service {
		for _, method := range service.Method {
			name := service.GetName() + "." + method.GetName()
			entries["RPC "+name] = fmt.Sprintf(
				"%s (stream=%t) -> %s (stream=%t)", method.GetInputType(), method.GetClientStreaming(),
				method.GetOutputType(), method.GetServerStreaming(),
			)
			if rule, ok := pb.GetExtension(method.GetOptions(), annotations.E_Http).(*annotations.HttpRule); ok && rule != nil {
				for _, binding := range append([]*annotations.HttpRule{rule}, rule.AdditionalBindings...) {
					route := pb.Clone(binding).(*annotations.HttpRule)
					route.AdditionalBindings = nil
					entries["HTTP "+name+" "+route.String()] = ""
				}
			}
		}
	}
	return entries
}
