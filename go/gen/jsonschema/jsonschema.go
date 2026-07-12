// SPDX-License-Identifier: Apache-2.0

// Package jsonschema derives a JSON Schema (draft 2020-12) from the ModDef
// Protobuf descriptor set, honoring the ModDef v0.4 encoding conventions:
//
//   - oneof fields serialize as a tagged object keyed by the oneof field name
//     (spec/adr/0001); exactly one arm must be present.
//   - enums serialize as their bare proto value-name string (spec/adr/0002).
//   - JSON/YAML object keys use the proto field name (snake_case), matching the
//     spec examples (point_id, value_type, scale_ref, base_quantity, ...).
//   - Rational, maps (FlagSet.bits, SelectorRef.cases), etc. fall out naturally.
//
// The Protobuf descriptor set is the single source of truth (the .proto files),
// so the schema can never drift from the schema package.
package jsonschema

import (
	"encoding/json"
	"fmt"

	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

// SchemaID is the canonical $id used for $schema references.
const SchemaID = "https://schema.moddef.org/v1/moddef.schema.json"

// RootMessage is the document root that the schema validates by default.
const RootMessage = "ModDefDocument"

type obj = map[string]any

// Generate walks the descriptor set and returns indented JSON Schema bytes.
func Generate(fds *descriptorpb.FileDescriptorSet) ([]byte, error) {
	files, err := protodesc.NewFiles(fds)
	if err != nil {
		return nil, fmt.Errorf("build descriptor files: %w", err)
	}

	defs := obj{}
	files.RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		addMessages(fd.Messages(), defs)
		addEnums(fd.Enums(), defs)
		return true
	})

	if _, ok := defs[RootMessage]; !ok {
		return nil, fmt.Errorf("root message %q not found in descriptors", RootMessage)
	}

	root := obj{
		"$schema":     "https://json-schema.org/draft/2020-12/schema",
		"$id":         SchemaID,
		"title":       "ModDef Document",
		"description": "Generated from the ModDef Protobuf schema (moddef.v1). Do not edit by hand.",
		"$ref":        "#/$defs/" + RootMessage,
		"$defs":       defs,
	}
	return json.MarshalIndent(root, "", "  ")
}

func addMessages(mds protoreflect.MessageDescriptors, defs obj) {
	for i := 0; i < mds.Len(); i++ {
		md := mds.Get(i)
		if md.IsMapEntry() {
			continue // synthetic map-entry messages are represented inline
		}
		defs[string(md.Name())] = messageSchema(md)
		addMessages(md.Messages(), defs) // nested (none today, but be safe)
		addEnums(md.Enums(), defs)
	}
}

func addEnums(eds protoreflect.EnumDescriptors, defs obj) {
	for i := 0; i < eds.Len(); i++ {
		ed := eds.Get(i)
		names := make([]any, 0, ed.Values().Len())
		for j := 0; j < ed.Values().Len(); j++ {
			names = append(names, string(ed.Values().Get(j).Name()))
		}
		defs[string(ed.Name())] = obj{
			"type": "string",
			"enum": names,
		}
	}
}

func messageSchema(md protoreflect.MessageDescriptor) obj {
	props := obj{}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		props[string(f.Name())] = fieldSchema(f)
	}

	schema := obj{
		"type":                 "object",
		"additionalProperties": false,
	}
	if len(props) > 0 {
		schema["properties"] = props
	}

	// Real oneofs become a tagged object: exactly one arm key present.
	var allOf []any
	for i := 0; i < md.Oneofs().Len(); i++ {
		od := md.Oneofs().Get(i)
		if od.IsSynthetic() { // proto3 `optional` — not a real oneof
			continue
		}
		arms := make([]any, 0, od.Fields().Len())
		for j := 0; j < od.Fields().Len(); j++ {
			f := od.Fields().Get(j)
			arms = append(arms, obj{"required": []any{string(f.Name())}})
		}
		allOf = append(allOf, obj{"oneOf": arms})
	}
	if len(allOf) > 0 {
		schema["allOf"] = allOf
	}
	return schema
}

func fieldSchema(f protoreflect.FieldDescriptor) obj {
	switch {
	case f.IsMap():
		// map<K,V> -> JSON object; keys are strings, values typed.
		return obj{
			"type":                 "object",
			"additionalProperties": scalarOrRef(f.MapValue()),
		}
	case f.IsList():
		return obj{
			"type":  "array",
			"items": scalarOrRef(f),
		}
	default:
		return scalarOrRef(f)
	}
}

// scalarOrRef returns the schema for a single value of f (ignoring list/map).
func scalarOrRef(f protoreflect.FieldDescriptor) obj {
	switch f.Kind() {
	case protoreflect.BoolKind:
		return obj{"type": "boolean"}
	case protoreflect.StringKind:
		return obj{"type": "string"}
	case protoreflect.BytesKind:
		return obj{"type": "string", "contentEncoding": "base64"}
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return obj{"type": "number"}
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return obj{"type": "integer"}
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return obj{"type": "integer", "minimum": 0}
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		// proto3 JSON encodes 64-bit ints as strings; accept both for ergonomics.
		return obj{"type": []any{"integer", "string"}}
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return obj{"type": []any{"integer", "string"}, "minimum": 0}
	case protoreflect.EnumKind:
		return obj{"$ref": "#/$defs/" + string(f.Enum().Name())}
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return obj{"$ref": "#/$defs/" + string(f.Message().Name())}
	default:
		return obj{}
	}
}
