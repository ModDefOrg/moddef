// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"math/big"
	"testing"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// End-to-end SunSpec-style decode: ac_power uses a scale_ref to ac_power_sf,
// resolved automatically across the device's points.
func TestDecodeAllResolvesScaleRef(t *testing.T) {
	sf := &moddefv1.Point{PointId: "ac_power_sf", StorageType: moddefv1.StorageType_S16,
		ValueType: prim(moddefv1.PrimitiveType_INT32), Mapping: &moddefv1.Mapping{}}
	power := &moddefv1.Point{PointId: "ac_power", StorageType: moddefv1.StorageType_S16,
		ValueType: prim(moddefv1.PrimitiveType_DECIMAL), Mapping: &moddefv1.Mapping{},
		Transform: &moddefv1.Transform{ScaleRef: &moddefv1.ScaleRef{PointId: "ac_power_sf", Mode: moddefv1.ScaleMode_POW10}}}

	dev := &moddefv1.DeviceProfile{Blocks: []*moddefv1.RegisterBlock{{Points: []*moddefv1.Point{sf, power}}}}

	// sf = -1 (0xFFFF), raw power = 2301 -> 230.1
	regs := map[string][]uint16{
		"ac_power_sf": {0xFFFF},
		"ac_power":    {2301},
	}

	out, err := DecodeAll(AllPoints(dev), regs)
	if err != nil {
		t.Fatal(err)
	}
	if out["ac_power_sf"].(int64) != -1 {
		t.Errorf("sf = %v, want -1", out["ac_power_sf"])
	}
	r, ok := out["ac_power"].(*big.Rat)
	if !ok || r.Cmp(big.NewRat(2301, 10)) != 0 {
		t.Errorf("ac_power = %v, want 2301/10 (230.1)", out["ac_power"])
	}
}
