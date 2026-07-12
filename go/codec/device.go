// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"math/big"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// AllPoints flattens every point across a device profile's blocks.
func AllPoints(dev *moddefv1.DeviceProfile) []*moddefv1.Point {
	var pts []*moddefv1.Point
	for _, b := range dev.GetBlocks() {
		pts = append(pts, b.GetPoints()...)
	}
	return pts
}

// referencedPoints returns the set of point ids referenced by any point's
// scale_ref or selector_ref (i.e. values that must be resolved into Context
// before the dependent points can be decoded).
func referencedPoints(points []*moddefv1.Point) map[string]bool {
	refs := map[string]bool{}
	for _, p := range points {
		if t := p.GetTransform(); t != nil {
			if sr := t.GetScaleRef(); sr != nil {
				refs[sr.GetPointId()] = true
			}
		}
		if sr := p.GetSelectorRef(); sr != nil {
			refs[sr.GetPointId()] = true
		}
	}
	return refs
}

// ResolveContext decodes the points that other points reference and returns a
// Context holding their integer values, so scale_ref/selector_ref can be
// applied. regsByPoint maps point_id -> raw registers.
func ResolveContext(points []*moddefv1.Point, regsByPoint map[string][]uint16) *Context {
	needed := referencedPoints(points)
	ctx := &Context{Refs: map[string]int64{}}
	for _, p := range points {
		if !needed[p.GetPointId()] {
			continue
		}
		regs, ok := regsByPoint[p.GetPointId()]
		if !ok {
			continue
		}
		if v, err := DecodePoint(p, regs, nil); err == nil {
			if iv, ok := asInt(v); ok {
				ctx.Refs[p.GetPointId()] = iv
			}
		}
	}
	return ctx
}

// DecodeAll resolves cross-point references then decodes every supplied point
// whose registers are present, returning point_id -> typed value.
func DecodeAll(points []*moddefv1.Point, regsByPoint map[string][]uint16) (map[string]any, error) {
	ctx := ResolveContext(points, regsByPoint)
	out := map[string]any{}
	for _, p := range points {
		regs, ok := regsByPoint[p.GetPointId()]
		if !ok {
			continue
		}
		v, err := DecodePoint(p, regs, ctx)
		if err != nil {
			return nil, err
		}
		out[p.GetPointId()] = v
	}
	return out, nil
}

func asInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case uint64:
		return int64(x), true
	case *big.Rat:
		return ratRound(x), true
	default:
		return 0, false
	}
}
