// Package core loads and serializes ModDef documents across the three
// equivalent encodings (.moddef.yaml, .moddef.json, .moddef) defined in spec
// §4. ModDef's JSON convention (snake_case keys, bare enum names, tagged
// oneof) is valid proto3 JSON, so JSON and YAML round-trip through protojson
// and the binary leg is the deterministic Protobuf encoding.
package core

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"
)

// Format identifies a ModDef encoding.
type Format int

const (
	FormatUnknown Format = iota
	FormatYAML
	FormatJSON
	FormatBinary
)

func (f Format) String() string {
	switch f {
	case FormatYAML:
		return "yaml"
	case FormatJSON:
		return "json"
	case FormatBinary:
		return "binary"
	default:
		return "unknown"
	}
}

// DetectFormat infers the encoding from a file path's extension.
func DetectFormat(path string) Format {
	switch {
	case strings.HasSuffix(path, ".moddef.yaml"), strings.HasSuffix(path, ".moddef.yml"):
		return FormatYAML
	case strings.HasSuffix(path, ".moddef.json"):
		return FormatJSON
	case strings.HasSuffix(path, ".moddef"):
		return FormatBinary
	default:
		return FormatUnknown
	}
}

// Load reads and parses a ModDef document, inferring its format from the path.
func Load(path string) (*moddefv1.ModDefDocument, Format, error) {
	f := DetectFormat(path)
	if f == FormatUnknown {
		return nil, f, fmt.Errorf("cannot determine ModDef format from %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, f, err
	}
	doc, err := Unmarshal(data, f)
	return doc, f, err
}

// Unmarshal parses bytes in the given format into a ModDefDocument.
func Unmarshal(data []byte, f Format) (*moddefv1.ModDefDocument, error) {
	doc := &moddefv1.ModDefDocument{}
	switch f {
	case FormatBinary:
		if err := proto.Unmarshal(data, doc); err != nil {
			return nil, fmt.Errorf("decode binary: %w", err)
		}
	case FormatJSON:
		if err := protojson.Unmarshal(data, doc); err != nil {
			return nil, fmt.Errorf("decode json: %w", err)
		}
	case FormatYAML:
		jsonBytes, err := yamlToJSON(data)
		if err != nil {
			return nil, fmt.Errorf("decode yaml: %w", err)
		}
		if err := protojson.Unmarshal(jsonBytes, doc); err != nil {
			return nil, fmt.Errorf("decode yaml->json: %w", err)
		}
	default:
		return nil, fmt.Errorf("unknown format")
	}
	return doc, nil
}

// Marshal serializes a document to the given format.
func Marshal(doc *moddefv1.ModDefDocument, f Format) ([]byte, error) {
	switch f {
	case FormatBinary:
		return proto.MarshalOptions{Deterministic: true}.Marshal(doc)
	case FormatJSON:
		b, err := protojson.MarshalOptions{UseProtoNames: true, Indent: "  "}.Marshal(doc)
		if err != nil {
			return nil, err
		}
		// protojson output is non-deterministic in whitespace; normalize via
		// a stable re-encode so conversions are reproducible.
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, err
		}
		out, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return nil, err
		}
		return append(out, '\n'), nil
	case FormatYAML:
		jsonBytes, err := Marshal(doc, FormatJSON)
		if err != nil {
			return nil, err
		}
		var v any
		if err := json.Unmarshal(jsonBytes, &v); err != nil {
			return nil, err
		}
		return yaml.Marshal(v)
	default:
		return nil, fmt.Errorf("unknown format")
	}
}

// Convert loads inPath and writes it to outPath in outPath's format.
func Convert(inPath, outPath string) error {
	doc, _, err := Load(inPath)
	if err != nil {
		return err
	}
	outFmt := DetectFormat(outPath)
	if outFmt == FormatUnknown {
		return fmt.Errorf("cannot determine output format from %q", outPath)
	}
	out, err := Marshal(doc, outFmt)
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, out, 0o644)
}

func yamlToJSON(data []byte) ([]byte, error) {
	var v any
	if err := yaml.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}
