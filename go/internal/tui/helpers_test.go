// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/ModDefOrg/moddef/go/codec"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

var testEnums = enumIndex{
	"mode": {TypeId: "mode", Values: []*moddefv1.EnumValue{{Value: 0, Name: "off"}, {Value: 2, Name: "auto"}}},
}

func prim(p moddefv1.PrimitiveType) *moddefv1.ValueType {
	return &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: p}}
}

func enumVT(id string) *moddefv1.ValueType {
	return &moddefv1.ValueType{Kind: &moddefv1.ValueType_EnumRef{EnumRef: &moddefv1.EnumRef{TypeId: id}}}
}

func TestFormatValue(t *testing.T) {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		v    any
		vt   *moddefv1.ValueType
		prec uint32
		want string
	}{
		{nil, nil, 0, "—"},
		{codec.Unavailable{Meaning: "not fitted"}, nil, 0, "n/a"},
		{true, nil, 0, "true"},
		{int64(-5), nil, 0, "-5"},
		{uint64(7), nil, 0, "7"},
		{big.NewRat(2301, 10), nil, 0, "230.1"},
		{big.NewRat(1, 3), nil, 0, "0.333"},
		{big.NewRat(230, 1), nil, 0, "230"},
		{big.NewRat(2301, 10), nil, 2, "230.10"},
		{49.98765, nil, 0, "49.988"},
		{50.0, nil, 0, "50"},
		{"SDM630", nil, 0, "SDM630"},
		{[]byte{0xde, 0xad}, nil, 0, "de ad"},
		{[]string{}, nil, 0, "none"},
		{[]string{"fault", "warn"}, nil, 0, "fault, warn"},
		{ts, nil, 0, "2026-01-02T03:04:05Z"},
		{map[string]any{"b": true, "a": uint64(1)}, nil, 0, "a=1 b=true"},
		{uint64(2), enumVT("mode"), 0, "auto"},
		{uint64(9), enumVT("mode"), 0, "9"},
	}
	for _, c := range cases {
		if got := formatValue(c.v, c.vt, c.prec, testEnums); got != c.want {
			t.Errorf("formatValue(%#v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestParseValue(t *testing.T) {
	flags := &moddefv1.ValueType{Kind: &moddefv1.ValueType_Flags{Flags: &moddefv1.FlagSet{Bits: map[uint32]string{0: "a", 3: "b"}}}}
	u16 := moddefv1.StorageType_U16
	cases := []struct {
		vt   *moddefv1.ValueType
		st   moddefv1.StorageType
		in   string
		want any
	}{
		{prim(moddefv1.PrimitiveType_UINT32), u16, "42", int64(42)},
		{prim(moddefv1.PrimitiveType_UINT32), u16, "0x10", int64(16)},
		{prim(moddefv1.PrimitiveType_UINT64), moddefv1.StorageType_U64, "18446744073709551615", uint64(18446744073709551615)},
		{prim(moddefv1.PrimitiveType_INT32), moddefv1.StorageType_S16, "-3", int64(-3)},
		{prim(moddefv1.PrimitiveType_DECIMAL), u16, "16.5", big.NewRat(33, 2)},
		{nil, moddefv1.StorageType_IEEE754_F32, "1.25", big.NewRat(5, 4)},
		{prim(moddefv1.PrimitiveType_BOOL), u16, "on", true},
		{prim(moddefv1.PrimitiveType_BOOL), u16, "0", false},
		{enumVT("mode"), u16, "AUTO", int64(2)},
		{enumVT("mode"), u16, "5", int64(5)},
		{prim(moddefv1.PrimitiveType_STRING), moddefv1.StorageType_STRING_ASCII, " hi ", " hi "},
		{prim(moddefv1.PrimitiveType_BYTES), moddefv1.StorageType_BYTES_RAW, "0xDE AD", []byte{0xde, 0xad}},
		{flags, u16, "a, b", []string{"a", "b"}},
		{prim(moddefv1.PrimitiveType_DATETIME), moddefv1.StorageType_U32, "2026-01-02T03:04:05Z", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
	}
	for _, c := range cases {
		got, err := parseValue(c.vt, c.st, c.in, testEnums)
		if err != nil {
			t.Errorf("parseValue(%q): %v", c.in, err)
			continue
		}
		if r, ok := c.want.(*big.Rat); ok {
			if gr, ok := got.(*big.Rat); !ok || gr.Cmp(r) != 0 {
				t.Errorf("parseValue(%q) = %v, want %v", c.in, got, r)
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseValue(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}

	bad := []struct {
		vt *moddefv1.ValueType
		in string
	}{
		{prim(moddefv1.PrimitiveType_UINT32), "1.5"},
		{prim(moddefv1.PrimitiveType_UINT32), ""},
		{prim(moddefv1.PrimitiveType_DECIMAL), "abc"},
		{prim(moddefv1.PrimitiveType_BOOL), "maybe"},
		{enumVT("mode"), "turbo"},
		{flags, "a, zzz"},
		{prim(moddefv1.PrimitiveType_BYTES), "xyz"},
	}
	for _, c := range bad {
		if v, err := parseValue(c.vt, u16, c.in, testEnums); err == nil {
			t.Errorf("parseValue(%q) = %v, want error", c.in, v)
		}
	}
}

func TestSparkline(t *testing.T) {
	if s := sparkline([]float64{5, 5, 5}, 10); s != "" {
		t.Errorf("flat series drew %q", s)
	}
	if s := sparkline([]float64{1}, 10); s != "" {
		t.Errorf("single sample drew %q", s)
	}
	if s := sparkline([]float64{0, 1, 2, 3, 4, 5, 6, 7}, 10); s != "▁▂▃▄▅▆▇█" {
		t.Errorf("ramp = %q", s)
	}
	if s := sparkline([]float64{9, 0, 7}, 2); s != "▁█" {
		t.Errorf("width-limited = %q", s)
	}
	var h []float64
	for i := range historyLen + 5 {
		h = pushSample(h, float64(i))
	}
	if len(h) != historyLen || h[0] != 5 {
		t.Errorf("history len=%d first=%v", len(h), h[0])
	}
}

func TestMeasurandTag(t *testing.T) {
	m := &moddefv1.MeasurandRef{
		BaseQuantity: "active_power", Direction: moddefv1.Direction_IMPORT, PhaseRef: moddefv1.PhaseRef_L1_N,
		Aggregation: moddefv1.Aggregation_INSTANTANEOUS, Accumulation: moddefv1.Accumulation_ACCUMULATION_INSTANTANEOUS,
	}
	if got := measurandTag(m); got != "active_power import L1-N" {
		t.Errorf("measurandTag = %q", got)
	}
	if measurandTag(nil) != "" {
		t.Error("nil measurand should be empty")
	}
}

func TestConstraintHint(t *testing.T) {
	p := &moddefv1.Point{Unit: "A", Write: &moddefv1.WriteSemantics{Constraints: &moddefv1.WriteConstraints{
		MinValue: &moddefv1.Rational{Numerator: 6, Denominator: 1},
		MaxValue: &moddefv1.Rational{Numerator: 32, Denominator: 1},
		Step:     &moddefv1.Rational{Numerator: 1, Denominator: 2},
	}}}
	if got := constraintHint(p, nil); got != "6…32, step 0.5 A" {
		t.Errorf("constraintHint = %q", got)
	}
	e := &moddefv1.Point{ValueType: enumVT("mode"), Write: &moddefv1.WriteSemantics{Constraints: &moddefv1.WriteConstraints{
		AllowedValues: []int64{0, 2},
	}}}
	if got := constraintHint(e, testEnums); got != "one of off, auto" {
		t.Errorf("constraintHint enum = %q", got)
	}
}
