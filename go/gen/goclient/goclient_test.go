// SPDX-License-Identifier: Apache-2.0

package goclient

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

func TestGenerateValidGoAndContent(t *testing.T) {
	doc := &moddefv1.ModDefDocument{
		DocId: "example.meter",
		Enums: []*moddefv1.EnumType{{TypeId: "device_status", Values: []*moddefv1.EnumValue{
			{Value: 0, Name: "OK"}, {Value: 2, Name: "FAULT"},
		}}},
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "m",
			Blocks: []*moddefv1.RegisterBlock{{
				Points: []*moddefv1.Point{{
					PointId: "frequency", Name: "Grid Frequency", Unit: "Hz",
					StorageType: moddefv1.StorageType_U16,
					Access:      moddefv1.AccessMode_READ_ONLY,
					Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_INPUT_REGISTER, Offset: 70, LengthWords: 1},
					Measurand:   &moddefv1.MeasurandRef{BaseQuantity: "frequency"},
				}},
			}},
		}},
	}

	src, err := Generate(doc, "meterclient")
	if err != nil {
		t.Fatal(err)
	}

	// Must be parseable Go (Generate already runs format.Source, but double-check).
	if _, err := parser.ParseFile(token.NewFileSet(), "out.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated code does not parse: %v", err)
	}

	// Collapse gofmt's column alignment so substring checks are whitespace-stable.
	norm := strings.Join(strings.Fields(string(src)), " ")
	for _, want := range []string{
		"package meterclient",
		"type DeviceStatus int64",
		"DeviceStatusOK DeviceStatus = 0",
		"DeviceStatusFAULT DeviceStatus = 2",
		"func (v DeviceStatus) String() string",
		"var Points = map[string]PointMeta{",
		`"frequency": {`,
		`BaseQuantity: "frequency"`,
		`Space: "INPUT_REGISTER"`,
	} {
		if !strings.Contains(norm, strings.Join(strings.Fields(want), " ")) {
			t.Errorf("generated code missing %q", want)
		}
	}
}
