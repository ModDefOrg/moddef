// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"fmt"
	"time"

	"github.com/ModDefOrg/moddef/go/codec"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// Modbus single-PDU practical caps (FC03/FC16). Reads and writes larger than
// one PDU — e.g. a 496-word OCMF blob — are chunked inside the executor.
const (
	maxReadWords  = 125
	maxWriteWords = 123
)

const defaultPollInterval = 250 * time.Millisecond

// RunCommand executes a §11.7 command: params are the caller's inputs keyed
// by CommandParam.field; the returned map holds the command's results keyed
// by CommandResult.field. Steps run strictly in declaration order; a poll
// step that exceeds its timeout_ms fails with ErrPollTimeout. Poll conditions
// are evaluated against the raw (pre-transform) integer value, and trigger
// writes are raw values, per the spec.
func (d *Device) RunCommand(ctx context.Context, commandID string, params map[string]any) (map[string]any, error) {
	var cmd *moddefv1.Command
	for _, c := range d.profile.GetCommands() {
		if c.GetCommandId() == commandID {
			cmd = c
			break
		}
	}
	if cmd == nil {
		return nil, fmt.Errorf("%w: %s", ErrCommandNotFound, commandID)
	}

	paramByField := map[string]*moddefv1.CommandParam{}
	for _, p := range cmd.GetParams() {
		paramByField[p.GetField()] = p
		if p.GetRequired() {
			if _, ok := params[p.GetField()]; !ok {
				return nil, fmt.Errorf("%w: %s", ErrRequiredParamMissing, p.GetField())
			}
		}
	}

	bindings := map[string]any{}
	for si, st := range cmd.GetSteps() {
		fail := func(err error) error {
			return fmt.Errorf("command %s step %d (%s): %w", commandID, si, st.GetName(), err)
		}
		switch {
		case st.GetWrite() != nil:
			if err := d.runWriteStep(ctx, st.GetWrite(), paramByField, params); err != nil {
				return nil, fail(err)
			}
		case st.GetPoll() != nil:
			if err := d.runPollStep(ctx, st.GetPoll()); err != nil {
				return nil, fail(err)
			}
		case st.GetRead() != nil:
			r := st.GetRead()
			v, err := d.readCommandPoint(ctx, r.GetPointId())
			if err != nil {
				return nil, fail(err)
			}
			if r.GetInto() != "" {
				bindings[r.GetInto()] = v
			}
		}
	}

	out := map[string]any{}
	for _, res := range cmd.GetResults() {
		if v, ok := bindings[res.GetFrom()]; ok {
			out[res.GetField()] = v
			continue
		}
		v, err := d.readCommandPoint(ctx, res.GetFrom())
		if err != nil {
			return nil, fmt.Errorf("command %s result %s: %w", commandID, res.GetField(), err)
		}
		out[res.GetField()] = v
	}
	return out, nil
}

func (d *Device) runWriteStep(ctx context.Context, w *moddefv1.WriteStep, paramByField map[string]*moddefv1.CommandParam, params map[string]any) error {
	if field := w.GetParam(); field != "" {
		cp, ok := paramByField[field]
		if !ok {
			return fmt.Errorf("%w: param %s", ErrStepReferenceNotFound, field)
		}
		v, ok := params[field]
		if !ok {
			return nil // optional param not supplied — skip its write
		}
		// A param carries its own wire mapping; encode through a synthetic
		// point so the shared codec handles storage/order/strings.
		sp := &moddefv1.Point{
			PointId:     "param:" + field,
			StorageType: cp.GetStorageType(),
			ValueType:   cp.GetValueType(),
			Mapping:     cp.GetMapping(),
		}
		regs, err := codec.EncodePoint(sp, v, nil)
		if err != nil {
			return err
		}
		space := cp.GetMapping().GetSpace()
		if space == moddefv1.AddressSpace_ADDRESS_SPACE_UNSPECIFIED {
			space = moddefv1.AddressSpace_HOLDING_REGISTER
		}
		return d.writeChunked(ctx, space, uint16(cp.GetMapping().GetOffset()), regs)
	}

	tr := w.GetTrigger()
	if tr == nil {
		return fmt.Errorf("%w: write step sets neither param nor trigger", ErrStepReferenceNotFound)
	}
	tp, ok := d.points[tr.GetPointId()]
	if !ok {
		return fmt.Errorf("%w: point %s", ErrStepReferenceNotFound, tr.GetPointId())
	}
	space, off, err := d.pointLocation(ctx, tp)
	if err != nil {
		return err
	}
	// Trigger values are raw register values (§11.7): encode through the
	// point's storage/mapping only, bypassing transform/value_type.
	raw := &moddefv1.Point{PointId: tp.GetPointId(), StorageType: tp.GetStorageType(), Mapping: tp.GetMapping()}
	regs, err := codec.EncodePoint(raw, tr.GetValue(), nil)
	if err != nil {
		return err
	}
	return d.writeChunked(ctx, space, off, regs)
}

func (d *Device) runPollStep(ctx context.Context, p *moddefv1.PollStep) error {
	pt, ok := d.points[p.GetPointId()]
	if !ok {
		return fmt.Errorf("%w: point %s", ErrStepReferenceNotFound, p.GetPointId())
	}
	interval := defaultPollInterval
	if p.GetIntervalMs() > 0 {
		interval = time.Duration(p.GetIntervalMs()) * time.Millisecond
	}
	var deadline time.Time
	if p.GetTimeoutMs() > 0 {
		deadline = time.Now().Add(time.Duration(p.GetTimeoutMs()) * time.Millisecond)
	}
	for {
		raw, err := d.readRawInt(ctx, pt)
		if err != nil {
			return err
		}
		if conditionMet(p.GetUntil(), raw) {
			return nil
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return fmt.Errorf("%w: %s after %dms", ErrPollTimeout, p.GetPointId(), p.GetTimeoutMs())
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

// conditionMet evaluates a §11.7 poll exit condition against a raw integer.
func conditionMet(c *moddefv1.Condition, raw int64) bool {
	switch c.GetOp() {
	case moddefv1.ConditionOp_EQ:
		return raw == c.GetValue()
	case moddefv1.ConditionOp_NE:
		return raw != c.GetValue()
	case moddefv1.ConditionOp_MASK:
		return raw&c.GetMask() == c.GetValue()
	case moddefv1.ConditionOp_RANGE:
		return raw >= c.GetMin() && raw <= c.GetMax()
	}
	return false
}

// readRawInt reads a point and decodes its raw (pre-transform) integer value.
func (d *Device) readRawInt(ctx context.Context, p *moddefv1.Point) (int64, error) {
	regs, err := d.readRegisters(ctx, p)
	if err != nil {
		return 0, err
	}
	raw := &moddefv1.Point{PointId: p.GetPointId(), StorageType: p.GetStorageType(), Mapping: p.GetMapping()}
	v, err := codec.DecodePoint(raw, regs, nil)
	if err != nil {
		return 0, err
	}
	iv, ok := asInt(v)
	if !ok {
		return 0, fmt.Errorf("poll point %s did not decode to an integer (got %T)", p.GetPointId(), v)
	}
	return iv, nil
}

// readCommandPoint reads and decodes a point for a read step or result,
// honouring length_ref and chunking reads larger than one Modbus PDU.
func (d *Device) readCommandPoint(ctx context.Context, pointID string) (any, error) {
	p, ok := d.points[pointID]
	if !ok {
		return nil, fmt.Errorf("%w: point %s", ErrStepReferenceNotFound, pointID)
	}
	cctx, err := d.refContext(ctx, p)
	if err != nil {
		return nil, err
	}
	space, off, err := d.pointLocation(ctx, p)
	if err != nil {
		return nil, err
	}
	n, err := d.pointReadWords(ctx, p)
	if err != nil {
		return nil, err
	}
	var regs []uint16
	if space == moddefv1.AddressSpace_HOLDING_REGISTER || space == moddefv1.AddressSpace_INPUT_REGISTER {
		for n > 0 {
			c := n
			if c > maxReadWords {
				c = maxReadWords
			}
			part, err := d.readSpace(ctx, space, off, c)
			if err != nil {
				return nil, err
			}
			regs = append(regs, part...)
			off += c
			n -= c
		}
	} else {
		if regs, err = d.readSpace(ctx, space, off, n); err != nil {
			return nil, err
		}
	}
	// Decode at the runtime-resolved length: a length_ref-sized read is
	// shorter than the declared window, and string/bytes decoding uses the
	// register slice length.
	return codec.DecodePoint(p, regs, cctx)
}

// writeChunked writes registers in ≤123-word slices (single-PDU cap).
func (d *Device) writeChunked(ctx context.Context, space moddefv1.AddressSpace, off uint16, regs []uint16) error {
	if space == moddefv1.AddressSpace_COIL {
		return d.t.WriteCoil(ctx, off, len(regs) > 0 && regs[0] != 0)
	}
	if space != moddefv1.AddressSpace_HOLDING_REGISTER {
		return fmt.Errorf("%w: cannot write %s space", ErrNotWritable, space)
	}
	for len(regs) > 0 {
		n := len(regs)
		if n > maxWriteWords {
			n = maxWriteWords
		}
		if err := d.t.WriteHolding(ctx, off, regs[:n]); err != nil {
			return err
		}
		off += uint16(n)
		regs = regs[n:]
	}
	return nil
}
