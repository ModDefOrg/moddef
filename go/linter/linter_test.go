// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

func voltagePoint(unit string) *moddefv1.ModDefDocument {
	return &moddefv1.ModDefDocument{
		DocId: "d", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "dev",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER, StartOffset: 0, LengthWords: 10,
				Points: []*moddefv1.Point{{
					PointId: "v", Name: "V", Description: "d", Access: moddefv1.AccessMode_READ_ONLY,
					StorageType: moddefv1.StorageType_U16,
					ValueType:   &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: moddefv1.PrimitiveType_DECIMAL}},
					Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 0, LengthWords: 1},
					Unit:        unit,
					Measurand:   &moddefv1.MeasurandRef{BaseQuantity: "voltage"},
				}},
			}},
		}},
	}
}

func has102(r Result) bool {
	for _, f := range r.Findings {
		if f.Rule == "MDE102" {
			return true
		}
	}
	return false
}

func TestCatalogDrivenUnitCheck(t *testing.T) {
	ext := &External{Catalog: map[string]string{"voltage": "V"}}

	// kV is compatible with canonical V (same family).
	if has102(Lint(voltagePoint("kV"), ext)) {
		t.Error("kV should be compatible with canonical V")
	}
	// A is a different family -> MDE102.
	if !has102(Lint(voltagePoint("A"), ext)) {
		t.Error("A should be incompatible with voltage (canonical V)")
	}
}

func TestUnknownBaseQuantityViaCatalog(t *testing.T) {
	ext := &External{Catalog: map[string]string{"voltage": "V"}} // no "current"
	doc := voltagePoint("V")
	doc.Devices[0].Blocks[0].Points[0].Measurand.BaseQuantity = "not_in_catalog"
	r := Lint(doc, ext)
	found := false
	for _, f := range r.Findings {
		if f.Rule == "MDE101" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected MDE101 for base quantity absent from catalog; got %v", r.Findings)
	}
}

func TestUnitsCompatible(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"kW", "W", true}, {"mV", "V", true}, {"kWh", "Wh", true},
		{"A", "V", false}, {"Hz", "W", false}, {"degC", "K", true},
		{"W", "W", true}, {"unknownX", "unknownX", true}, {"unknownX", "W", false},
	}
	for _, c := range cases {
		if got := unitsCompatible(c.a, c.b); got != c.want {
			t.Errorf("unitsCompatible(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
