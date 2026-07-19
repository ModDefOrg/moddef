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

// composedDoc builds a document with composed points supplied by mk, laid over
// a 20-word holding block.
func composedDoc(points ...*moddefv1.Point) *moddefv1.ModDefDocument {
	return &moddefv1.ModDefDocument{
		DocId: "d", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "dev",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER, StartOffset: 0, LengthWords: 20,
				Points: points,
			}},
		}},
	}
}

// embeddedComposedPoint is an Iskra-style same-word composed point: 24-bit
// mantissa + 8-bit exponent windows over one 2-word mapping at offset.
func embeddedComposedPoint(id string, offset uint32) *moddefv1.Point {
	return &moddefv1.Point{
		PointId: id, Name: id, Description: "d", Access: moddefv1.AccessMode_READ_ONLY,
		StorageType: moddefv1.StorageType_COMPOSED,
		ValueType:   &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: moddefv1.PrimitiveType_DECIMAL}},
		Mapping: &moddefv1.Mapping{
			Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: offset, LengthWords: 2,
			Composed: &moddefv1.ComposedMapping{
				Kind: moddefv1.ComposedKind_MANTISSA_EXPONENT, Base: 10,
				Mantissa: &moddefv1.Mapping{LengthWords: 2, StorageType: moddefv1.StorageType_S32, BitOffset: 0, BitLength: 24},
				Exponent: &moddefv1.Mapping{LengthWords: 2, StorageType: moddefv1.StorageType_S16, BitOffset: 24, BitLength: 8},
			},
		},
	}
}

func rules(r Result) map[string]int {
	out := map[string]int{}
	for _, f := range r.Findings {
		out[f.Rule]++
	}
	return out
}

func TestComposedEmbeddedSameWordLintsClean(t *testing.T) {
	r := Lint(composedDoc(embeddedComposedPoint("p", 0)), nil)
	got := rules(r)
	for _, rule := range []string{"MDE301", "MDE303", "MDE408"} {
		if got[rule] > 0 {
			t.Errorf("unexpected %s: %v", rule, r.Findings)
		}
	}
}

func TestComposedPointsMayOverlapEachOther(t *testing.T) {
	// Interleaved mantissa/exponent pools: two composed points whose parent
	// read windows overlap must NOT trip MDE301.
	a := embeddedComposedPoint("a", 0)
	b := embeddedComposedPoint("b", 1)
	if got := rules(Lint(composedDoc(a, b), nil)); got["MDE301"] > 0 {
		t.Errorf("composed/composed overlap should be exempt from MDE301")
	}
}

func TestComposedOverlapWithPlainPointStillErrors(t *testing.T) {
	plain := &moddefv1.Point{
		PointId: "plain", Name: "plain", Description: "d", Access: moddefv1.AccessMode_READ_ONLY,
		StorageType: moddefv1.StorageType_U16,
		ValueType:   &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: moddefv1.PrimitiveType_UINT32}},
		Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 1, LengthWords: 1},
	}
	if got := rules(Lint(composedDoc(embeddedComposedPoint("a", 0), plain), nil)); got["MDE301"] == 0 {
		t.Errorf("composed overlapping a plain point must still be MDE301")
	}
}

func TestComposedBitWindowExceedsSubWindow(t *testing.T) {
	p := embeddedComposedPoint("p", 0)
	p.Mapping.Composed.Exponent.BitOffset = 28 // [28,36) > 32 bits
	if got := rules(Lint(composedDoc(p), nil)); got["MDE303"] == 0 {
		t.Errorf("bit window past the sub-mapping width must be MDE303")
	}
}

func TestComposedOverlappingBitWindows(t *testing.T) {
	p := embeddedComposedPoint("p", 0)
	p.Mapping.Composed.Exponent.BitOffset = 20 // [20,28) overlaps mantissa [0,24)
	if got := rules(Lint(composedDoc(p), nil)); got["MDE408"] == 0 {
		t.Errorf("overlapping mantissa/exponent bit windows must be MDE408")
	}
}

func TestComposedSubMappingOutsideParentWindow(t *testing.T) {
	// Absolute (non-window-relative) offsets are the expected authoring
	// mistake: sub-mapping words land outside the parent window.
	p := embeddedComposedPoint("p", 5)
	p.Mapping.Composed.Mantissa.Offset = 5
	p.Mapping.Composed.Exponent.Offset = 5
	if got := rules(Lint(composedDoc(p), nil)); got["MDE408"] == 0 {
		t.Errorf("sub-mapping outside the parent window must be MDE408")
	}
}

func TestComposedParentWindowRequired(t *testing.T) {
	p := embeddedComposedPoint("p", 0)
	p.Mapping.LengthWords = 0
	if got := rules(Lint(composedDoc(p), nil)); got["MDE408"] == 0 {
		t.Errorf("composed mapping without length_words must be MDE408")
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
