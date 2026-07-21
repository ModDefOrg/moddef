// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"fmt"
	"math"
	"math/big"

	"github.com/ModDefOrg/moddef/go/codec"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// WritePoint encodes and writes a single point by id, validating access mode
// and §11.4 write constraints (in engineering units). It accepts the value
// kinds codec.EncodePoint accepts.
func (d *Device) WritePoint(ctx context.Context, pointID string, v any) error {
	p, ok := d.points[pointID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPointNotFound, pointID)
	}
	if !writable(p) {
		return fmt.Errorf("%w: %s", ErrNotWritable, pointID)
	}
	if err := validateWrite(p, v); err != nil {
		return err
	}
	space, off, err := d.pointLocation(ctx, p)
	if err != nil {
		return err
	}
	if space == moddefv1.AddressSpace_COIL {
		on := false
		switch x := v.(type) {
		case bool:
			on = x
		default:
			if iv, ok := asInt(v); ok {
				on = iv != 0
			}
		}
		return d.t.WriteCoil(ctx, off, on)
	}
	if space != moddefv1.AddressSpace_HOLDING_REGISTER {
		return fmt.Errorf("%w: cannot write %s space", ErrNotWritable, space)
	}
	cctx, err := d.refContext(ctx, p)
	if err != nil {
		return err
	}
	regs, err := codec.EncodePoint(p, v, cctx)
	if err != nil {
		return err
	}
	return d.t.WriteHolding(ctx, off, regs)
}

func writable(p *moddefv1.Point) bool {
	switch p.GetAccess() {
	case moddefv1.AccessMode_WRITE_ONLY, moddefv1.AccessMode_READ_WRITE, moddefv1.AccessMode_COMMAND:
		return true
	}
	return false
}

// validateWrite checks §11.4 write constraints against the engineering value:
// allowed_values, then min/max, then step alignment (relative to min when set).
func validateWrite(p *moddefv1.Point, v any) error {
	w := p.GetWrite().GetConstraints()
	if w == nil {
		return nil
	}
	num, isNum := asFloat(v)

	if allowed := w.GetAllowedValues(); len(allowed) > 0 {
		if isNum {
			iv := int64(math.Round(num))
			for _, a := range allowed {
				if a == iv {
					return nil
				}
			}
		}
		return fmt.Errorf("%w: %s: value %v not in allowed_values", ErrWriteConstraint, p.GetPointId(), v)
	}
	if !isNum {
		return nil
	}
	if min := w.GetMinValue(); min.GetDenominator() != 0 {
		if num < float64(min.GetNumerator())/float64(min.GetDenominator()) {
			return fmt.Errorf("%w: %s: value %v below minimum", ErrWriteConstraint, p.GetPointId(), v)
		}
	}
	if max := w.GetMaxValue(); max.GetDenominator() != 0 {
		if num > float64(max.GetNumerator())/float64(max.GetDenominator()) {
			return fmt.Errorf("%w: %s: value %v above maximum", ErrWriteConstraint, p.GetPointId(), v)
		}
	}
	if step := w.GetStep(); step.GetDenominator() != 0 && step.GetNumerator() != 0 {
		s := float64(step.GetNumerator()) / float64(step.GetDenominator())
		base := 0.0
		if min := w.GetMinValue(); min.GetDenominator() != 0 {
			base = float64(min.GetNumerator()) / float64(min.GetDenominator())
		}
		k := (num - base) / s
		if math.Abs(k-math.Round(k)) > 1e-9 {
			return fmt.Errorf("%w: %s: value %v not aligned to step", ErrWriteConstraint, p.GetPointId(), v)
		}
	}
	return nil
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case *big.Rat:
		f, _ := x.Float64()
		return f, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
