// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"math/big"
	"reflect"
	"testing"
	"time"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// assertEqual compares decode outputs, treating *big.Rat by value.
func assertEqual(t *testing.T, got, want any) {
	t.Helper()
	if gr, ok := got.(*big.Rat); ok {
		wr, ok := want.(*big.Rat)
		if !ok || gr.Cmp(wr) != 0 {
			t.Fatalf("got %v, want %v", got, want)
		}
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

// roundtrip: value -> registers -> value must be stable.
func roundtrip(t *testing.T, p *moddefv1.Point, v any, ctx *Context) {
	t.Helper()
	regs, err := EncodePoint(p, v, ctx)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodePoint(p, regs, ctx)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertEqual(t, got, v)
}

func TestRoundTripScaledU16(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping: &moddefv1.Mapping{}, Transform: &moddefv1.Transform{Scale: &moddefv1.Rational{Numerator: 1, Denominator: 100}}}
	roundtrip(t, p, big.NewRat(1234, 100), nil)
}

func TestRoundTripSignedS32(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S32, ValueType: prim(moddefv1.PrimitiveType_INT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	roundtrip(t, p, int64(-123456), nil)
}

func TestRoundTripU32LittleWord(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32, ValueType: prim(moddefv1.PrimitiveType_UINT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_LITTLE_ENDIAN}}
	roundtrip(t, p, uint64(0xDEADBEEF), nil)
}

func TestRoundTripFloat32(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_IEEE754_F32, ValueType: prim(moddefv1.PrimitiveType_FLOAT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	roundtrip(t, p, float64(float32(3.14159)), nil)
}

func TestRoundTripScaleRefPOW10(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_S16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping:   &moddefv1.Mapping{},
		Transform: &moddefv1.Transform{ScaleRef: &moddefv1.ScaleRef{PointId: "sf", Mode: moddefv1.ScaleMode_POW10}}}
	ctx := &Context{Refs: map[string]int64{"sf": -2}}
	roundtrip(t, p, big.NewRat(123, 100), ctx) // 1.23 -> raw 123 -> 1.23
}

func TestRoundTripFlags(t *testing.T) {
	fl := &moddefv1.FlagSet{Bits: map[uint32]string{0: "a", 1: "b", 2: "c"}}
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32,
		ValueType: &moddefv1.ValueType{Kind: &moddefv1.ValueType_Flags{Flags: fl}},
		Mapping:   &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	roundtrip(t, p, []string{"a", "c"}, nil)
}

func TestRoundTripDateTime(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U32, ValueType: prim(moddefv1.PrimitiveType_DATETIME),
		Mapping:  &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN},
		Datetime: &moddefv1.DateTimeSpec{Encoding: moddefv1.DateTimeEncoding_EPOCH_S}}
	roundtrip(t, p, time.Unix(1700000000, 0).UTC(), nil)
}

func TestRoundTripBCD(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_BCD, ValueType: prim(moddefv1.PrimitiveType_UINT32),
		Mapping: &moddefv1.Mapping{ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN}}
	roundtrip(t, p, int64(1234), nil)
}

func TestRoundTripString(t *testing.T) {
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_STRING_ASCII, ValueType: prim(moddefv1.PrimitiveType_STRING),
		Mapping: &moddefv1.Mapping{LengthWords: 4, ByteOrder: moddefv1.ByteOrder_BIG_ENDIAN, WordOrder: moddefv1.WordOrder_WORD_BIG_ENDIAN,
			StringEncoding: &moddefv1.StringEncoding{Charset: moddefv1.Charset_ASCII, Padding: moddefv1.Padding_PADDING_NULL,
				Termination: moddefv1.Termination_NULL_TERMINATED}}}
	roundtrip(t, p, "Hello", nil)
}

func TestRoundTripWithOffset(t *testing.T) {
	// value = raw/10 + 5  ->  raw = (value-5)*10
	p := &moddefv1.Point{StorageType: moddefv1.StorageType_U16, ValueType: prim(moddefv1.PrimitiveType_DECIMAL),
		Mapping: &moddefv1.Mapping{},
		Transform: &moddefv1.Transform{
			Scale:  &moddefv1.Rational{Numerator: 1, Denominator: 10},
			Offset: &moddefv1.Rational{Numerator: 5, Denominator: 1}}}
	roundtrip(t, p, big.NewRat(255, 10), nil) // 25.5 = 205/10 + 5
}
