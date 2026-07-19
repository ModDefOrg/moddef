// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"math/big"
	"testing"
	"time"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

func prim(t moddefv1.PrimitiveType) *moddefv1.ValueType {
	return &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: t}}
}

func mustRat(t *testing.T, v any) *big.Rat {
	t.Helper()
	r, ok := v.(*big.Rat)
	if !ok {
		t.Fatalf("expected *big.Rat, got %T (%v)", v, v)
	}
	return r
}

func TestDecodeScaledU16(t *testing.T) {
	p := &moddefv1.Point{
		StorageType: moddefv1.StorageType_U16,
		ValueType:   prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:     &moddefv1.Mapping{},
		Transform:   &moddefv1.Transform{Scale: &moddefv1.Rational{Numerator: 1, Denominator: 100}},
	}
	got, err := DecodePoint(p, []uint16{1234}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(1234, 100)) != 0 {
		t.Errorf("got %s, want 1234/100", r.RatString())
	}
}

func TestDecodeSignedS16(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S16, ValueType: prim(moddefv1.PrimitiveType_INT32), Mapping: &moddefv1.Mapping{}}
	got, err := DecodePoint(p, []uint16{0xFFFF}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.(int64) != -1 {
		t.Errorf("got %v, want -1", got)
	}
}

func TestDecodeU32WordOrder(t *testing.T) {
	// 0x00010002 == 65538, big word order.
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32, ValueType: prim(moddefv1.PrimitiveType_UINT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	got, _ := DecodePoint(p, []uint16{0x0001, 0x0002}, nil)
	if got.(uint64) != 65538 {
		t.Errorf("big word: got %v want 65538", got)
	}
	// Same value, little word order: registers swapped.
	p.Mapping.WordOrder = moddefv1.WordOrder_WORD_LITTLE_ENDIAN
	got, _ = DecodePoint(p, []uint16{0x0002, 0x0001}, nil)
	if got.(uint64) != 65538 {
		t.Errorf("little word: got %v want 65538", got)
	}
}

func TestDecodeFloat32(t *testing.T) {
	// 1.5f == 0x3FC00000
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_IEEE754_F32, ValueType: prim(moddefv1.PrimitiveType_FLOAT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	got, _ := DecodePoint(p, []uint16{0x3FC0, 0x0000}, nil)
	if got.(float64) != 1.5 {
		t.Errorf("got %v want 1.5", got)
	}
}

func TestDecodeScaleRefPOW10(t *testing.T) {
	// SunSpec: value = raw * 10^sf. raw=100, sf=-2 -> 1.0
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:   &moddefv1.Mapping{},
		Transform: &moddefv1.Transform{ScaleRef: &moddefv1.ScaleRef{PointId: "sf", Mode: moddefv1.ScaleMode_POW10}}}
	ctx := &Context{Refs: map[string]int64{"sf": -2}}
	got, err := DecodePoint(p, []uint16{100}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(1, 1)) != 0 {
		t.Errorf("got %s want 1", r.RatString())
	}
	// positive sf: raw=5, sf=3 -> 5000
	ctx.Refs["sf"] = 3
	got, _ = DecodePoint(p, []uint16{5}, ctx)
	if r := mustRat(t, got); r.Cmp(big.NewRat(5000, 1)) != 0 {
		t.Errorf("got %s want 5000", r.RatString())
	}
}

func TestDecodeScaleRefUnresolved(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:   &moddefv1.Mapping{},
		Transform: &moddefv1.Transform{ScaleRef: &moddefv1.ScaleRef{PointId: "sf", Mode: moddefv1.ScaleMode_POW10}}}
	if _, err := DecodePoint(p, []uint16{100}, &Context{}); err == nil {
		t.Error("expected error when scale_ref is unresolved")
	}
}

func TestDecodeSentinel(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:  &moddefv1.Mapping{},
		NaValues: []*moddefv1.NaValue{{Raw: -32768, Meaning: "not_implemented"}}}
	got, _ := DecodePoint(p, []uint16{0x8000}, nil)
	u, ok := got.(Unavailable)
	if !ok {
		t.Fatalf("got %T, want Unavailable", got)
	}
	if u.Meaning != "not_implemented" {
		t.Errorf("meaning %q", u.Meaning)
	}
	// a real value is not unavailable
	got, _ = DecodePoint(p, []uint16{0x0064}, nil)
	if _, ok := got.(Unavailable); ok {
		t.Error("0x0064 should not be unavailable")
	}
}

func TestDecodeFlags(t *testing.T) {
	fl := &moddefv1.FlagSet{Bits: map[uint32]string{0: "over_voltage", 1: "under_voltage", 2: "over_temperature"}}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32,
		ValueType: &moddefv1.ValueType{Kind: &moddefv1.ValueType_Flags{Flags: fl}},
		Mapping:   &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	got, _ := DecodePoint(p, []uint16{0x0000, 0x0005}, nil) // bits 0 and 2
	names := got.([]string)
	want := []string{"over_voltage", "over_temperature"}
	if len(names) != 2 || names[0] != want[0] || names[1] != want[1] {
		t.Errorf("got %v want %v", names, want)
	}
}

func TestDecodeComposed(t *testing.T) {
	// mantissa=5 @reg0, exponent=2 @reg1, base 10 -> 500
	c := &moddefv1.ComposedMapping{
		Base:     10,
		Mantissa: &moddefv1.Mapping{Offset: 0},
		Exponent: &moddefv1.Mapping{Offset: 1},
	}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_COMPOSED, Mapping: &moddefv1.Mapping{Composed: c}}
	got, err := DecodePoint(p, []uint16{5, 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(500, 1)) != 0 {
		t.Errorf("got %s want 500", r.RatString())
	}
}

// embeddedSub builds a §14 bit-windowed composed sub-mapping over a shared
// word window (embedded decade exponent).
func embeddedSub(st moddefv1.StorageType, words, bitOff, bitLen uint32) *moddefv1.Mapping {
	return &moddefv1.Mapping{
		LengthWords: words,
		ByteOrder:   moddefv1.ByteOrder_BIG_ENDIAN,
		WordOrder:   moddefv1.WordOrder_WORD_BIG_ENDIAN,
		StorageType: st,
		BitOffset:   bitOff,
		BitLength:   bitLen,
	}
}

func TestDecodeComposedEmbeddedExponent(t *testing.T) {
	// Iskra T6: signed 24-bit mantissa in bits 0-23 and signed 8-bit decade
	// exponent in bits 24-31 of the same 32-bit word. Vendor manual example:
	// FD 01 E2 40 = 123456 * 10^-3 = 123.456.
	c := &moddefv1.ComposedMapping{
		Base:     10,
		Kind:     moddefv1.ComposedKind_MANTISSA_EXPONENT,
		Mantissa: embeddedSub(moddefv1.StorageType_S32, 2, 0, 24),
		Exponent: embeddedSub(moddefv1.StorageType_S16, 2, 24, 8),
	}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_COMPOSED,
		Mapping: &moddefv1.Mapping{LengthWords: 2, Composed: c}}

	got, err := DecodePoint(p, []uint16{0xFD01, 0xE240}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(123456, 1000)) != 0 {
		t.Errorf("got %s want 123.456", r.RatString())
	}

	// Negative mantissa: -123456 is 0xFE1DC0 in 24-bit two's complement.
	got, err = DecodePoint(p, []uint16{0xFDFE, 0x1DC0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(-123456, 1000)) != 0 {
		t.Errorf("got %s want -123.456", r.RatString())
	}
}

func TestDecodeComposedEmbeddedUnsignedMantissa(t *testing.T) {
	// Iskra T5: unsigned 24-bit mantissa — a set bit 23 must NOT sign-extend.
	c := &moddefv1.ComposedMapping{
		Base:     10,
		Kind:     moddefv1.ComposedKind_MANTISSA_EXPONENT,
		Mantissa: embeddedSub(moddefv1.StorageType_U32, 2, 0, 24),
		Exponent: embeddedSub(moddefv1.StorageType_S16, 2, 24, 8),
	}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_COMPOSED,
		Mapping: &moddefv1.Mapping{LengthWords: 2, Composed: c}}

	got, err := DecodePoint(p, []uint16{0x0080, 0x0000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(8388608, 1)) != 0 {
		t.Errorf("got %s want 8388608", r.RatString())
	}
}

func TestDecodeComposedEmbedded56BitMantissa(t *testing.T) {
	// Eaton PXM 4000/6000/8000 "GENERAL FORMAT": 8-bit exponent in the top
	// byte of the scaling register, 56-bit mantissa across the rest of the
	// 4-word window. 123456789 * 10^-1 = 12345678.9.
	c := &moddefv1.ComposedMapping{
		Base:     10,
		Kind:     moddefv1.ComposedKind_MANTISSA_EXPONENT,
		Mantissa: embeddedSub(moddefv1.StorageType_U64, 4, 0, 56),
		Exponent: embeddedSub(moddefv1.StorageType_S16, 4, 56, 8),
	}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_COMPOSED,
		Mapping: &moddefv1.Mapping{LengthWords: 4, Composed: c}}

	got, err := DecodePoint(p, []uint16{0xFF00, 0x0000, 0x075B, 0xCD15}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(1234567890, 100)) != 0 {
		t.Errorf("got %s want 12345678.9", r.RatString())
	}
}

func TestDecodeDateTimeEpoch(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32, ValueType: prim(moddefv1.PrimitiveType_DATETIME),
		Mapping:  &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN},
		Datetime: &moddefv1.DateTimeSpec{Encoding: moddefv1.DateTimeEncoding_EPOCH_S}}
	// 1_700_000_000 = 0x6553F100
	got, _ := DecodePoint(p, []uint16{0x6553, 0xF100}, nil)
	tm := got.(time.Time)
	if tm.Unix() != 1700000000 {
		t.Errorf("got %d want 1700000000", tm.Unix())
	}
}

func TestDecodeBCD(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_BCD, ValueType: prim(moddefv1.PrimitiveType_UINT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	got, _ := DecodePoint(p, []uint16{0x1234}, nil) // BCD 1234
	if got.(int64) != 1234 {
		t.Errorf("got %v want 1234", got)
	}
}

func TestDecodeRegisterFields(t *testing.T) {
	// 0x01_02_0003 -> major=1, minor=2, patch=3
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32, ValueType: prim(moddefv1.PrimitiveType_UINT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN},
		Fields: []*moddefv1.RegisterField{
			{FieldId: "major", BitOffset: 24, BitLength: 8},
			{FieldId: "minor", BitOffset: 16, BitLength: 8},
			{FieldId: "patch", BitOffset: 0, BitLength: 16},
		}}
	got, _ := DecodePoint(p, []uint16{0x0102, 0x0003}, nil)
	fields := got.(map[string]any)
	if fields["major"].(uint64) != 1 || fields["minor"].(uint64) != 2 || fields["patch"].(uint64) != 3 {
		t.Errorf("got %v", fields)
	}
}

func TestDecodeString(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_STRING_ASCII, ValueType: prim(moddefv1.PrimitiveType_STRING),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN,
			StringEncoding: &moddefv1.StringEncoding{Charset: moddefv1.Charset_ASCII, Termination: moddefv1.Termination_NULL_TERMINATED}}}
	// "AB" then null
	got, _ := DecodePoint(p, []uint16{0x4142, 0x0000}, nil)
	if got.(string) != "AB" {
		t.Errorf("got %q want AB", got)
	}
}

func TestDecodeSelectorRefCases(t *testing.T) {
	// §10.5: an energy register whose scale is selected by a format register
	// (e.g. Eaton IQ decade multiplier). Case 0 -> Wh/1000, case 1 -> Wh.
	p := &moddefv1.Point{
		PointId:     "energy",
		StorageType: moddefv1.StorageType_U32,
		ValueType:   prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:     &moddefv1.Mapping{LengthWords: 2},
		SelectorRef: &moddefv1.SelectorRef{
			PointId: "fmt",
			Cases: map[int64]*moddefv1.SelectorCase{
				0: {Scale: &moddefv1.Rational{Numerator: 1, Denominator: 1000}, Unit: "kWh"},
				1: {Scale: &moddefv1.Rational{Numerator: 1, Denominator: 1}, Unit: "kWh"},
			},
		},
	}
	ctx := &Context{Refs: map[string]int64{"fmt": 0}}
	got, err := DecodePoint(p, []uint16{0, 5000}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(5, 1)) != 0 {
		t.Errorf("case 0: got %s, want 5", r.RatString())
	}
	ctx.Refs["fmt"] = 1
	got, err = DecodePoint(p, []uint16{0, 5000}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(5000, 1)) != 0 {
		t.Errorf("case 1: got %s, want 5000", r.RatString())
	}
	// Unresolved selector or unmatched case falls back to the point transform.
	got, err = DecodePoint(p, []uint16{0, 5000}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := mustRat(t, got); r.Cmp(big.NewRat(5000, 1)) != 0 {
		t.Errorf("fallback: got %s, want raw 5000", r.RatString())
	}
}
