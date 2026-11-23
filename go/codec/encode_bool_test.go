// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// A BOOL point with allowed_values [0, 1] is written with int64 values by the
// TUI; 1 must encode as 1, not fall through to 0.
func TestEncodeBoolAcceptsIntegers(t *testing.T) {
	p := &moddefv1.Point{
		StorageType: moddefv1.StorageType_U16,
		ValueType:   &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: moddefv1.PrimitiveType_BOOL}},
	}
	for _, c := range []struct {
		v    any
		want uint16
	}{{true, 1}, {false, 0}, {int64(1), 1}, {int64(0), 0}, {1, 1}, {uint64(1), 1}} {
		got, err := EncodePoint(p, c.v, nil)
		if err != nil {
			t.Fatalf("%#v: %v", c.v, err)
		}
		if len(got) != 1 || got[0] != c.want {
			t.Fatalf("%#v: got %v, want [%d]", c.v, got, c.want)
		}
	}
	if _, err := EncodePoint(p, "yes", nil); err == nil {
		t.Fatal("string value: want error")
	}
}
