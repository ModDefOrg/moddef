// SPDX-License-Identifier: Apache-2.0

// Package client is the runtime device facade (spec §32): it wraps a Modbus
// Transport and a ModDef device profile to provide point- and measurand-based
// reads, decoding raw registers with go/codec and resolving scale_ref /
// selector_ref automatically.
//
// Scope: points with a register/bit mapping (INPUT/HOLDING registers, and
// COIL/DISCRETE bits), including SunSpec discovery blocks (the model chain is
// walked to resolve model-relative offsets). Composed (multi-register) values
// decode via go/codec directly but are not yet read through this facade.
package client

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ModDefOrg/moddef/go/codec"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

var (
	ErrPointNotFound         = errors.New("point not found")
	ErrMeasurandNotSupported = errors.New("measurand not supported")
	ErrAmbiguous             = errors.New("measurand query is ambiguous")
	ErrUnsupportedMapping    = errors.New("facade does not support this mapping (discovery/composed without an explicit window)")
	ErrNotWritable           = errors.New("point is not writable")
	ErrWriteConstraint       = errors.New("write constraint violated")
	ErrCommandNotFound       = errors.New("command not found")
	ErrRequiredParamMissing  = errors.New("required command param missing")
	ErrPollTimeout           = errors.New("poll step timed out")
	ErrStepReferenceNotFound = errors.New("command step reference not found")
)

// Transport performs Modbus register/bit operations. Implementations wrap an
// RTU/TCP client; offsets are 0-based (spec §7.1).
type Transport interface {
	ReadHolding(ctx context.Context, offset, quantity uint16) ([]uint16, error)
	ReadInput(ctx context.Context, offset, quantity uint16) ([]uint16, error)
	ReadCoils(ctx context.Context, offset, quantity uint16) ([]bool, error)
	ReadDiscrete(ctx context.Context, offset, quantity uint16) ([]bool, error)
	WriteHolding(ctx context.Context, offset uint16, values []uint16) error
	WriteCoil(ctx context.Context, offset uint16, value bool) error
}

// MeasurandQuery selects a point by its semantic tuple. Zero-valued (UNSPECIFIED)
// qualifiers are wildcards; BaseQuantity is required.
type MeasurandQuery struct {
	BaseQuantity string
	Direction    moddefv1.Direction
	PhaseRef     moddefv1.PhaseRef
	Aggregation  moddefv1.Aggregation
	Location     moddefv1.MeasurementLocation
	Accumulation moddefv1.Accumulation
}

// Device is a transport-bound view of one device profile.
type Device struct {
	profile   *moddefv1.DeviceProfile
	t         Transport
	points    map[string]*moddefv1.Point
	pointBlk  map[string]*moddefv1.RegisterBlock // owning block (for discovery + space)
	order     []*moddefv1.Point
	modelBase map[string]uint32 // cached resolved data base per discovery block id
}

// sunsMarker is "SunS" as two big-endian 16-bit words.
var sunsMarker = [2]uint16{0x5375, 0x6E53}

// New binds a transport to the named device profile in doc (or the only one).
func New(doc *moddefv1.ModDefDocument, deviceID string, t Transport) (*Device, error) {
	var prof *moddefv1.DeviceProfile
	for _, d := range doc.GetDevices() {
		if deviceID == "" || d.GetDeviceId() == deviceID {
			prof = d
			break
		}
	}
	if prof == nil {
		return nil, fmt.Errorf("device profile %q not found", deviceID)
	}
	dev := &Device{profile: prof, t: t,
		points: map[string]*moddefv1.Point{}, pointBlk: map[string]*moddefv1.RegisterBlock{},
		modelBase: map[string]uint32{}}
	for _, b := range prof.GetBlocks() {
		for _, p := range b.GetPoints() {
			dev.points[p.GetPointId()] = p
			dev.pointBlk[p.GetPointId()] = b
			dev.order = append(dev.order, p)
		}
	}
	return dev, nil
}

// PointInfo is a point together with the register block that declares it.
type PointInfo struct {
	Point *moddefv1.Point
	Block *moddefv1.RegisterBlock
}

// Points lists every point of the bound profile in declaration order.
func (d *Device) Points() []PointInfo {
	out := make([]PointInfo, 0, len(d.order))
	for _, p := range d.order {
		out = append(out, PointInfo{Point: p, Block: d.pointBlk[p.GetPointId()]})
	}
	return out
}

// Profile returns the bound device profile (metadata, blocks, commands).
func (d *Device) Profile() *moddefv1.DeviceProfile { return d.profile }

// ReadPoint reads and decodes a single point by id.
func (d *Device) ReadPoint(ctx context.Context, pointID string) (any, error) {
	p, ok := d.points[pointID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPointNotFound, pointID)
	}
	cctx, err := d.refContext(ctx, p)
	if err != nil {
		return nil, err
	}
	regs, err := d.readRegisters(ctx, p)
	if err != nil {
		return nil, err
	}
	return codec.DecodePoint(p, regs, cctx)
}

// ReadMeasurand finds the point matching the query and reads it.
func (d *Device) ReadMeasurand(ctx context.Context, q MeasurandQuery) (any, error) {
	var matches []*moddefv1.Point
	for _, p := range d.order {
		if measurandMatches(p.GetMeasurand(), q) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("%w: %s", ErrMeasurandNotSupported, q.BaseQuantity)
	case 1:
		return d.ReadPoint(ctx, matches[0].GetPointId())
	default:
		return nil, fmt.Errorf("%w: %s (%d points match)", ErrAmbiguous, q.BaseQuantity, len(matches))
	}
}

func measurandMatches(m *moddefv1.MeasurandRef, q MeasurandQuery) bool {
	if m == nil || m.GetBaseQuantity() != q.BaseQuantity {
		return false
	}
	if q.Direction != moddefv1.Direction_DIRECTION_UNSPECIFIED && m.GetDirection() != q.Direction {
		return false
	}
	if q.PhaseRef != moddefv1.PhaseRef_PHASE_REF_UNSPECIFIED && m.GetPhaseRef() != q.PhaseRef {
		return false
	}
	if q.Aggregation != moddefv1.Aggregation_AGGREGATION_UNSPECIFIED && m.GetAggregation() != q.Aggregation {
		return false
	}
	if q.Location != moddefv1.MeasurementLocation_LOCATION_UNSPECIFIED && m.GetLocation() != q.Location {
		return false
	}
	if q.Accumulation != moddefv1.Accumulation_ACCUMULATION_UNSPECIFIED && m.GetAccumulation() != q.Accumulation {
		return false
	}
	return true
}

// refContext reads any points referenced by p's scale_ref/selector_ref so the
// codec can apply dynamic scaling.
func (d *Device) refContext(ctx context.Context, p *moddefv1.Point) (*codec.Context, error) {
	cctx := &codec.Context{Refs: map[string]int64{}}
	add := func(id string) error {
		rp, ok := d.points[id]
		if !ok {
			return fmt.Errorf("%w: scale/selector ref %s", ErrPointNotFound, id)
		}
		regs, err := d.readRegisters(ctx, rp)
		if err != nil {
			return err
		}
		v, err := codec.DecodePoint(rp, regs, nil)
		if err != nil {
			return err
		}
		if iv, ok := asInt(v); ok {
			cctx.Refs[id] = iv
		}
		return nil
	}
	if t := p.GetTransform(); t != nil && t.GetScaleRef() != nil {
		if err := add(t.GetScaleRef().GetPointId()); err != nil {
			return nil, err
		}
	}
	if sr := p.GetSelectorRef(); sr != nil {
		if err := add(sr.GetPointId()); err != nil {
			return nil, err
		}
	}
	return cctx, nil
}

func (d *Device) readRegisters(ctx context.Context, p *moddefv1.Point) ([]uint16, error) {
	// Composed points are readable when the parent mapping declares the window
	// covering both sub-mappings (§14); sub-mapping offsets are relative to it.
	if p.GetStorageType() == moddefv1.StorageType_COMPOSED && p.GetMapping().GetLengthWords() == 0 {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedMapping, p.GetPointId())
	}
	space, off, err := d.pointLocation(ctx, p)
	if err != nil {
		return nil, err
	}
	n, err := d.pointReadWords(ctx, p)
	if err != nil {
		return nil, err
	}
	return d.readSpace(ctx, space, off, n)
}

// pointLocation resolves the address space and register offset of p,
// including SunSpec discovery blocks.
func (d *Device) pointLocation(ctx context.Context, p *moddefv1.Point) (moddefv1.AddressSpace, uint16, error) {
	m := p.GetMapping()
	if m == nil {
		return 0, 0, fmt.Errorf("point %s has no mapping", p.GetPointId())
	}
	blk := d.pointBlk[p.GetPointId()]
	space := m.GetSpace()
	if space == moddefv1.AddressSpace_ADDRESS_SPACE_UNSPECIFIED && blk != nil {
		space = blk.GetSpace()
	}
	off := uint16(m.GetOffset())
	if blk != nil && blk.GetDiscovery() != nil {
		base, err := d.resolveModelBase(ctx, blk)
		if err != nil {
			return 0, 0, err
		}
		off = uint16(base + m.GetModelRelativeOffset())
	}
	return space, off, nil
}

// pointReadWords is the effective register count for reading p: the static
// pointWords, or — when the mapping sets length_ref (§11.7.1) — the decoded
// value of the referenced point, clamped to length_words as an upper bound.
func (d *Device) pointReadWords(ctx context.Context, p *moddefv1.Point) (uint16, error) {
	m := p.GetMapping()
	lr := m.GetLengthRef()
	if lr == nil {
		return uint16(pointWords(p)), nil
	}
	rp, ok := d.points[lr.GetPointId()]
	if !ok {
		return 0, fmt.Errorf("%w: length_ref %s", ErrPointNotFound, lr.GetPointId())
	}
	// MDE506 forbids chains/cycles; guard so a bad document cannot recurse.
	if rp.GetMapping().GetLengthRef() != nil {
		return 0, fmt.Errorf("%w: chained length_ref via %s", ErrUnsupportedMapping, rp.GetPointId())
	}
	regs, err := d.readRegisters(ctx, rp)
	if err != nil {
		return 0, err
	}
	v, err := codec.DecodePoint(rp, regs, nil)
	if err != nil {
		return 0, err
	}
	iv, ok := asInt(v)
	if !ok || iv < 0 {
		return 0, fmt.Errorf("length_ref %s did not decode to a non-negative integer (got %v)", rp.GetPointId(), v)
	}
	n := uint32(iv)
	if maxWords := m.GetLengthWords(); maxWords > 0 && n > maxWords {
		n = maxWords
	}
	return uint16(n), nil
}

func (d *Device) readSpace(ctx context.Context, space moddefv1.AddressSpace, off, n uint16) ([]uint16, error) {
	switch space {
	case moddefv1.AddressSpace_HOLDING_REGISTER:
		return d.t.ReadHolding(ctx, off, n)
	case moddefv1.AddressSpace_INPUT_REGISTER:
		return d.t.ReadInput(ctx, off, n)
	case moddefv1.AddressSpace_COIL:
		bits, err := d.t.ReadCoils(ctx, off, 1)
		return bitsToWord(bits), err
	case moddefv1.AddressSpace_DISCRETE_INPUT:
		bits, err := d.t.ReadDiscrete(ctx, off, 1)
		return bitsToWord(bits), err
	default:
		return nil, fmt.Errorf("unspecified address space")
	}
}

// resolveModelBase probes the discovery anchors for the SunS marker, walks the
// (model_id, length) chain to the target model, and returns the register offset
// of that model's ID register (model_relative_offset 0, spec §7.3). Cached per
// block.
func (d *Device) resolveModelBase(ctx context.Context, blk *moddefv1.RegisterBlock) (uint32, error) {
	if b, ok := d.modelBase[blk.GetBlockId()]; ok {
		return b, nil
	}
	disc := blk.GetDiscovery()
	if disc.GetKind() != moddefv1.DiscoveryKind_SUNSPEC {
		return 0, fmt.Errorf("%w: unsupported discovery kind", ErrUnsupportedMapping)
	}
	space := blk.GetSpace()
	candidates := disc.GetAnchorCandidates()
	if len(candidates) == 0 {
		candidates = []uint32{40000, 50000, 0}
	}

	var anchor uint32
	found := false
	for _, c := range candidates {
		hdr, err := d.readSpace(ctx, space, uint16(c), 2)
		if err != nil || len(hdr) < 2 {
			continue
		}
		if hdr[0] == sunsMarker[0] && hdr[1] == sunsMarker[1] {
			anchor = c
			found = true
			break
		}
	}
	if !found {
		return 0, fmt.Errorf("%w: SunS marker not found at %v", ErrUnsupportedMapping, candidates)
	}

	// Walk model headers starting just after the marker.
	off := anchor + 2
	for i := 0; i < 256; i++ {
		hdr, err := d.readSpace(ctx, space, uint16(off), 2)
		if err != nil {
			return 0, err
		}
		id, length := uint32(hdr[0]), uint32(hdr[1])
		if id == 0xFFFF {
			break
		}
		if id == disc.GetModelId() {
			// Spec §7.3: model_relative_offset is measured from the model's ID
			// register (offset 0 = model id, 1 = length, data begins at 2).
			d.modelBase[blk.GetBlockId()] = off
			return off, nil
		}
		off += 2 + length
	}
	return 0, fmt.Errorf("%w: SunSpec model %d not found", ErrUnsupportedMapping, disc.GetModelId())
}

// pointWords is the register count to read for p.
func pointWords(p *moddefv1.Point) int {
	if n := int(p.GetMapping().GetLengthWords()); n > 0 {
		return n
	}
	switch p.GetStorageType() {
	case moddefv1.StorageType_U32, moddefv1.StorageType_S32, moddefv1.StorageType_IEEE754_F32, moddefv1.StorageType_U24:
		return 2
	case moddefv1.StorageType_U48, moddefv1.StorageType_S48:
		return 3
	case moddefv1.StorageType_U64, moddefv1.StorageType_S64, moddefv1.StorageType_IEEE754_F64:
		return 4
	default:
		return 1
	}
}

func bitsToWord(bits []bool) []uint16 {
	if len(bits) > 0 && bits[0] {
		return []uint16{1}
	}
	return []uint16{0}
}

func asInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case uint64:
		return int64(x), true
	case *big.Rat:
		if x.IsInt() {
			return x.Num().Int64(), true
		}
		f, _ := x.Float64()
		return int64(f), true
	default:
		return 0, false
	}
}
