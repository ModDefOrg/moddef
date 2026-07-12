// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strconv"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// safeIntMax is the largest integer JSON numbers represent exactly (2^53).
// Per ADR-0008, integers within ±safeIntMax are emitted as JSON numbers;
// larger magnitudes are emitted as quoted strings (proto3-JSON style).
const safeIntMax = int64(1) << 53

// canonicalTree converts a document to a canonical Go value tree (ADR-0008):
// keys are proto field names, only populated fields are present (defaults
// omitted), enums are bare value names, oneof arms appear as their field name
// (tagged object), bytes are base64, and integers stay int64/uint64.
func canonicalTree(doc *moddefv1.ModDefDocument) map[string]any {
	return messageToAny(doc.ProtoReflect())
}

func messageToAny(m protoreflect.Message) map[string]any {
	out := map[string]any{}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		out[string(fd.Name())] = fieldToAny(fd, v)
		return true
	})
	return out
}

func fieldToAny(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch {
	case fd.IsMap():
		res := map[string]any{}
		v.Map().Range(func(mk protoreflect.MapKey, mv protoreflect.Value) bool {
			res[mk.String()] = scalarToAny(fd.MapValue(), mv)
			return true
		})
		return res
	case fd.IsList():
		list := v.List()
		arr := make([]any, 0, list.Len())
		for i := 0; i < list.Len(); i++ {
			arr = append(arr, scalarToAny(fd, list.Get(i)))
		}
		return arr
	default:
		return scalarToAny(fd, v)
	}
}

func scalarToAny(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return messageToAny(v.Message())
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return string(ev.Name())
		}
		return int64(v.Enum())
	case protoreflect.BoolKind:
		return v.Bool()
	case protoreflect.StringKind:
		return v.String()
	case protoreflect.BytesKind:
		return base64.StdEncoding.EncodeToString(v.Bytes())
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return v.Float()
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return v.Uint()
	default: // all signed integer kinds
		return v.Int()
	}
}

// canonicalJSON encodes a value tree as canonical JSON (sorted keys, 2-space
// indent, trailing newline, hybrid int representation).
func canonicalJSON(v any) []byte {
	var b bytes.Buffer
	encodeJSON(&b, v, 0)
	b.WriteByte('\n')
	return b.Bytes()
}

func encodeJSON(b *bytes.Buffer, v any, depth int) {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("{\n")
		for i, k := range keys {
			indent(b, depth+1)
			writeJSONString(b, k)
			b.WriteString(": ")
			encodeJSON(b, x[k], depth+1)
			if i < len(keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		indent(b, depth)
		b.WriteByte('}')
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, e := range x {
			indent(b, depth+1)
			encodeJSON(b, e, depth+1)
			if i < len(x)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		indent(b, depth)
		b.WriteByte(']')
	case string:
		writeJSONString(b, x)
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int64:
		if x > safeIntMax || x < -safeIntMax {
			writeJSONString(b, strconv.FormatInt(x, 10))
		} else {
			b.WriteString(strconv.FormatInt(x, 10))
		}
	case uint64:
		if x > uint64(safeIntMax) {
			writeJSONString(b, strconv.FormatUint(x, 10))
		} else {
			b.WriteString(strconv.FormatUint(x, 10))
		}
	case float64:
		b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
	default:
		b.WriteString("null")
	}
}

func indent(b *bytes.Buffer, depth int) {
	for i := 0; i < depth*2; i++ {
		b.WriteByte(' ')
	}
}

// writeJSONString writes a JSON string literal without HTML escaping.
func writeJSONString(b *bytes.Buffer, s string) {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // appends a trailing newline
	b.Write(bytes.TrimRight(tmp.Bytes(), "\n"))
}
