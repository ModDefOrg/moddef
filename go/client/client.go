// Package client is the runtime device facade (spec §32): it wraps a Modbus
// Transport and a ModDef device profile to provide point- and measurand-based
// reads, decoding raw registers with go/codec and resolving scale_ref /
// selector_ref automatically.
//
// Scope: points with a direct register mapping (INPUT/HOLDING registers, and
// COIL/DISCRETE bits) in non-discovery blocks. SunSpec discovery blocks and
// composed mappings decode via go/codec directly but are not yet read through
// this facade.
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
	ErrUnsupportedMapping    = errors.New("facade does not support this mapping (discovery/composed)")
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
	profile  *moddefv1.DeviceProfile
	t        Transport
	points   map[string]*moddefv1.Point
	inDiscov map[string]bool // point ids inside discovery blocks
	order    []*moddefv1.Point
}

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
	dev := &Device{profile: prof, t: t, points: map[string]*moddefv1.Point{}, inDiscov: map[string]bool{}}
	for _, b := range prof.GetBlocks() {
		discov := b.GetDiscovery() != nil
		for _, p := range b.GetPoints() {
			dev.points[p.GetPointId()] = p
			dev.order = append(dev.order, p)
			if discov {
				dev.inDiscov[p.GetPointId()] = true
			}
		}
	}
	return dev, nil
}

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
	if d.inDiscov[p.GetPointId()] || p.GetStorageType() == moddefv1.StorageType_COMPOSED {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedMapping, p.GetPointId())
	}
	m := p.GetMapping()
	if m == nil {
		return nil, fmt.Errorf("point %s has no mapping", p.GetPointId())
	}
	off := uint16(m.GetOffset())
	n := uint16(pointWords(p))
	switch m.GetSpace() {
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
		return nil, fmt.Errorf("point %s has unspecified address space", p.GetPointId())
	}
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
