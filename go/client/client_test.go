package client

import (
	"context"
	"errors"
	"math"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// mock is an in-memory Transport over fixed register banks.
type mock struct {
	holding, input  []uint16
	coils, discrete []bool
	wroteHolding    map[uint16][]uint16
}

func newMock() *mock {
	return &mock{holding: make([]uint16, 256), input: make([]uint16, 256),
		coils: make([]bool, 256), discrete: make([]bool, 256), wroteHolding: map[uint16][]uint16{}}
}
func (m *mock) ReadHolding(_ context.Context, off, n uint16) ([]uint16, error) {
	return m.holding[off : off+n], nil
}
func (m *mock) ReadInput(_ context.Context, off, n uint16) ([]uint16, error) {
	return m.input[off : off+n], nil
}
func (m *mock) ReadCoils(_ context.Context, off, n uint16) ([]bool, error) {
	return m.coils[off : off+n], nil
}
func (m *mock) ReadDiscrete(_ context.Context, off, n uint16) ([]bool, error) {
	return m.discrete[off : off+n], nil
}
func (m *mock) WriteHolding(_ context.Context, off uint16, v []uint16) error {
	m.wroteHolding[off] = v
	return nil
}
func (m *mock) WriteCoil(_ context.Context, off uint16, v bool) error {
	m.coils[off] = v
	return nil
}

func goldenDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.Abs(filepath.Join("..", "..", "fixtures", "golden"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEnergyMeterFacade(t *testing.T) {
	doc, _, err := core.Load(filepath.Join(goldenDir(t), "energy-meter", "energy-meter.moddef.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := newMock()
	m.input[70] = 5999              // frequency, scale 1/100 -> 59.99 Hz
	binF := math.Float32bits(230.0) // voltage_l1_n (IEEE f32)
	m.input[0], m.input[1] = uint16(binF>>16), uint16(binF)
	m.input[72], m.input[73] = 0x0012, 0xD687 // 1234567 -> /1000 = 1234.567 kWh

	dev, err := New(doc, "example-meter", m)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if r, _ := dev.ReadPoint(ctx, "frequency"); r.(*big.Rat).Cmp(big.NewRat(5999, 100)) != 0 {
		t.Errorf("frequency point = %v, want 59.99", r)
	}
	// by measurand
	fr, err := dev.ReadMeasurand(ctx, MeasurandQuery{BaseQuantity: "frequency"})
	if err != nil || fr.(*big.Rat).Cmp(big.NewRat(5999, 100)) != 0 {
		t.Errorf("frequency measurand = %v err=%v", fr, err)
	}
	v, err := dev.ReadMeasurand(ctx, MeasurandQuery{BaseQuantity: "voltage", PhaseRef: moddefv1.PhaseRef_L1_N})
	if err != nil || math.Abs(v.(float64)-230.0) > 1e-3 {
		t.Errorf("voltage L1-N = %v err=%v", v, err)
	}
	e, err := dev.ReadMeasurand(ctx, MeasurandQuery{BaseQuantity: "energy_active", Direction: moddefv1.Direction_IMPORT})
	if err != nil || e.(*big.Rat).Cmp(big.NewRat(1234567, 1000)) != 0 {
		t.Errorf("energy import = %v err=%v", e, err)
	}
	// unsupported measurand
	if _, err := dev.ReadMeasurand(ctx, MeasurandQuery{BaseQuantity: "current"}); !errors.Is(err, ErrMeasurandNotSupported) {
		t.Errorf("expected ErrMeasurandNotSupported, got %v", err)
	}
}

func TestFacadeResolvesScaleRef(t *testing.T) {
	// Two holding registers: power_sf @0, power @1 with scale_ref POW10.
	doc := &moddefv1.ModDefDocument{
		DocId: "inv", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "inv",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER,
				Points: []*moddefv1.Point{
					{PointId: "power_sf", StorageType: moddefv1.StorageType_S16,
						ValueType: prim(moddefv1.PrimitiveType_INT32),
						Mapping:   &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 0}},
					{PointId: "power", StorageType: moddefv1.StorageType_S16,
						ValueType: prim(moddefv1.PrimitiveType_DECIMAL), Unit: "W",
						Mapping:   &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 1},
						Transform: &moddefv1.Transform{ScaleRef: &moddefv1.ScaleRef{PointId: "power_sf", Mode: moddefv1.ScaleMode_POW10}},
						Measurand: &moddefv1.MeasurandRef{BaseQuantity: "active_power"}},
				},
			}},
		}},
	}
	m := newMock()
	m.holding[0] = 0xFFFF // sf = -1
	m.holding[1] = 2301   // 2301 * 10^-1 = 230.1

	dev, _ := New(doc, "", m)
	r, err := dev.ReadMeasurand(context.Background(), MeasurandQuery{BaseQuantity: "active_power"})
	if err != nil {
		t.Fatal(err)
	}
	if r.(*big.Rat).Cmp(big.NewRat(2301, 10)) != 0 {
		t.Errorf("power = %v, want 230.1", r)
	}
}

func prim(t moddefv1.PrimitiveType) *moddefv1.ValueType {
	return &moddefv1.ValueType{Kind: &moddefv1.ValueType_Primitive{Primitive: t}}
}
