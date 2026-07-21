// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// cmdMock extends mock with per-offset successive read values (for poll
// steps) and an ordered write log (for chunking/step-order assertions).
type cmdMock struct {
	*mock
	seq    map[uint16][]uint16 // successive single-word reads per offset
	writes []holdingWrite
}

type holdingWrite struct {
	off  uint16
	vals []uint16
}

func newCmdMock() *cmdMock { return &cmdMock{mock: newMockSize(1024), seq: map[uint16][]uint16{}} }

func (m *cmdMock) ReadHolding(ctx context.Context, off, n uint16) ([]uint16, error) {
	if vals, ok := m.seq[off]; ok && len(vals) > 0 {
		v := vals[0]
		if len(vals) > 1 {
			m.seq[off] = vals[1:]
		}
		return []uint16{v}, nil
	}
	return m.mock.ReadHolding(ctx, off, n)
}

func (m *cmdMock) WriteHolding(ctx context.Context, off uint16, v []uint16) error {
	m.writes = append(m.writes, holdingWrite{off, append([]uint16(nil), v...)})
	return m.mock.WriteHolding(ctx, off, v)
}

func loadCommandsFixture(t *testing.T) *moddefv1.ModDefDocument {
	t.Helper()
	doc, _, err := core.Load(filepath.Join(goldenDir(t), "commands", "commands.moddef.json"))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// --- WritePoint (standalone, before the executor layers on top) ----------- //

func TestWritePointScalar(t *testing.T) {
	doc := loadCommandsFixture(t)
	m := newCmdMock()
	dev, err := New(doc, "cmd-device", m)
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.WritePoint(context.Background(), "control", int64(3)); err != nil {
		t.Fatal(err)
	}
	if got := m.wroteHolding[10]; len(got) != 1 || got[0] != 3 {
		t.Errorf("control write = %v, want [3]", got)
	}
}

func TestWritePointString(t *testing.T) {
	doc := &moddefv1.ModDefDocument{
		DocId: "w", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "dev",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER,
				Points: []*moddefv1.Point{{
					PointId: "label", Access: moddefv1.AccessMode_READ_WRITE,
					StorageType: moddefv1.StorageType_STRING_ASCII,
					ValueType:   prim(moddefv1.PrimitiveType_STRING),
					Mapping: &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER,
						Offset: 4, LengthWords: 3,
						StringEncoding: &moddefv1.StringEncoding{Charset: moddefv1.Charset_ASCII}},
				}},
			}},
		}},
	}
	m := newCmdMock()
	dev, err := New(doc, "dev", m)
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.WritePoint(context.Background(), "label", "ABCD"); err != nil {
		t.Fatal(err)
	}
	want := []uint16{0x4142, 0x4344, 0x0000} // "AB", "CD", pad
	if got := m.wroteHolding[4]; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("string write = %#v, want %#v", got, want)
	}
}

func TestWritePointConstraints(t *testing.T) {
	pointWith := func(c *moddefv1.WriteConstraints) *moddefv1.ModDefDocument {
		return &moddefv1.ModDefDocument{
			DocId: "w", Version: "1",
			Devices: []*moddefv1.DeviceProfile{{
				DeviceId: "dev",
				Blocks: []*moddefv1.RegisterBlock{{
					Space: moddefv1.AddressSpace_HOLDING_REGISTER,
					Points: []*moddefv1.Point{{
						PointId: "sp", Access: moddefv1.AccessMode_READ_WRITE,
						StorageType: moddefv1.StorageType_U16,
						ValueType:   prim(moddefv1.PrimitiveType_UINT32),
						Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 0},
						Write:       &moddefv1.WriteSemantics{Constraints: c},
					}},
				}},
			}},
		}
	}
	ctx := context.Background()

	// allowed_values rejects out-of-set writes.
	dev, _ := New(pointWith(&moddefv1.WriteConstraints{AllowedValues: []int64{1, 2}}), "dev", newCmdMock())
	if err := dev.WritePoint(ctx, "sp", int64(5)); !errors.Is(err, ErrWriteConstraint) {
		t.Errorf("allowed_values: err = %v, want ErrWriteConstraint", err)
	}
	if err := dev.WritePoint(ctx, "sp", int64(2)); err != nil {
		t.Errorf("allowed_values accept: %v", err)
	}

	// min/max in engineering units.
	dev, _ = New(pointWith(&moddefv1.WriteConstraints{
		MinValue: &moddefv1.Rational{Numerator: 10, Denominator: 1},
		MaxValue: &moddefv1.Rational{Numerator: 20, Denominator: 1},
	}), "dev", newCmdMock())
	if err := dev.WritePoint(ctx, "sp", int64(5)); !errors.Is(err, ErrWriteConstraint) {
		t.Errorf("min: err = %v, want ErrWriteConstraint", err)
	}
	if err := dev.WritePoint(ctx, "sp", int64(25)); !errors.Is(err, ErrWriteConstraint) {
		t.Errorf("max: err = %v, want ErrWriteConstraint", err)
	}
	if err := dev.WritePoint(ctx, "sp", int64(15)); err != nil {
		t.Errorf("in-range: %v", err)
	}

	// step alignment relative to min.
	dev, _ = New(pointWith(&moddefv1.WriteConstraints{
		MinValue: &moddefv1.Rational{Numerator: 10, Denominator: 1},
		Step:     &moddefv1.Rational{Numerator: 5, Denominator: 1},
	}), "dev", newCmdMock())
	if err := dev.WritePoint(ctx, "sp", int64(13)); !errors.Is(err, ErrWriteConstraint) {
		t.Errorf("step: err = %v, want ErrWriteConstraint", err)
	}
	if err := dev.WritePoint(ctx, "sp", int64(20)); err != nil {
		t.Errorf("step aligned: %v", err)
	}
}

func TestWritePointAccess(t *testing.T) {
	doc := loadCommandsFixture(t)
	dev, err := New(doc, "cmd-device", newCmdMock())
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.WritePoint(context.Background(), "status", int64(1)); !errors.Is(err, ErrNotWritable) {
		t.Errorf("err = %v, want ErrNotWritable", err)
	}
	if err := dev.WritePoint(context.Background(), "nope", int64(1)); !errors.Is(err, ErrPointNotFound) {
		t.Errorf("err = %v, want ErrPointNotFound", err)
	}
}

// --- RunCommand ----------------------------------------------------------- //

func TestRunCommand(t *testing.T) {
	doc := loadCommandsFixture(t)
	m := newCmdMock()
	// busy bit clears on the second poll; progress enters [100,200] on the
	// second; status goes 0 on the second — each op must actually iterate.
	m.seq[12] = []uint16{1, 0}
	m.seq[11] = []uint16{5, 0}
	m.seq[13] = []uint16{40, 150}
	m.holding[20] = 2                             // result_length: 2 words of the 8-word window
	m.holding[21], m.holding[22] = 0xDEAD, 0xBEEF // result_data
	m.holding[23] = 0xFFFF                        // beyond the live length; must not be read

	dev, err := New(doc, "cmd-device", m)
	if err != nil {
		t.Fatal(err)
	}
	out, err := dev.RunCommand(context.Background(), "run_job",
		map[string]any{"mode": int64(7), "payload": []byte{1, 2, 3, 4}})
	if err != nil {
		t.Fatal(err)
	}

	// Step wire order: payload @0, mode @5, trigger @10.
	if len(m.writes) != 3 {
		t.Fatalf("writes = %v, want 3", m.writes)
	}
	if m.writes[0].off != 0 || len(m.writes[0].vals) != 4 ||
		m.writes[0].vals[0] != 0x0102 || m.writes[0].vals[1] != 0x0304 {
		t.Errorf("payload write = %+v", m.writes[0])
	}
	if m.writes[1].off != 5 || m.writes[1].vals[0] != 7 {
		t.Errorf("mode write = %+v", m.writes[1])
	}
	if m.writes[2].off != 10 || m.writes[2].vals[0] != 1 {
		t.Errorf("trigger write = %+v", m.writes[2])
	}

	// length_ref-sized read: 2 words -> 4 bytes, not the 8-word clamp.
	data, ok := out["data"].([]byte)
	if !ok || !bytes.Equal(data, []byte{0xDE, 0xAD, 0xBE, 0xEF}) {
		t.Errorf("data = %#v, want DE AD BE EF", out["data"])
	}
	if l, ok := out["length"].(uint64); !ok || l != 2 {
		t.Errorf("length = %#v, want 2", out["length"])
	}
}

func TestReadPointLengthRef(t *testing.T) {
	// length_ref is a point-level feature (§11.7.1): plain ReadPoint honours it.
	doc := loadCommandsFixture(t)
	m := newCmdMock()
	m.holding[20] = 3
	m.holding[21], m.holding[22], m.holding[23] = 0x0102, 0x0304, 0x0506
	dev, err := New(doc, "cmd-device", m)
	if err != nil {
		t.Fatal(err)
	}
	v, err := dev.ReadPoint(context.Background(), "result_data")
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := v.([]byte); !ok || !bytes.Equal(b, []byte{1, 2, 3, 4, 5, 6}) {
		t.Errorf("result_data = %#v, want 6 bytes", v)
	}
}

func TestRunCommandErrors(t *testing.T) {
	doc := loadCommandsFixture(t)
	ctx := context.Background()

	dev, _ := New(doc, "cmd-device", newCmdMock())
	if _, err := dev.RunCommand(ctx, "nope", nil); !errors.Is(err, ErrCommandNotFound) {
		t.Errorf("err = %v, want ErrCommandNotFound", err)
	}
	if _, err := dev.RunCommand(ctx, "run_job", map[string]any{"payload": []byte{1}}); !errors.Is(err, ErrRequiredParamMissing) {
		t.Errorf("err = %v, want ErrRequiredParamMissing", err)
	}
}

func TestRunCommandPollTimeout(t *testing.T) {
	doc := &moddefv1.ModDefDocument{
		DocId: "t", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "dev",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER,
				Points: []*moddefv1.Point{{
					PointId: "st", Access: moddefv1.AccessMode_READ_ONLY,
					StorageType: moddefv1.StorageType_U16,
					ValueType:   prim(moddefv1.PrimitiveType_UINT32),
					Mapping:     &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER, Offset: 0},
				}},
			}},
			Commands: []*moddefv1.Command{{
				CommandId: "wait",
				Steps: []*moddefv1.CommandStep{{
					Name: "poll",
					Step: &moddefv1.CommandStep_Poll{Poll: &moddefv1.PollStep{
						PointId:    "st",
						Until:      &moddefv1.Condition{Op: moddefv1.ConditionOp_EQ, Value: 1},
						IntervalMs: 5, TimeoutMs: 40,
					}},
				}},
			}},
		}},
	}
	dev, err := New(doc, "dev", newCmdMock())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dev.RunCommand(context.Background(), "wait", nil); !errors.Is(err, ErrPollTimeout) {
		t.Errorf("err = %v, want ErrPollTimeout", err)
	}
}

func TestRunCommandChunkedIO(t *testing.T) {
	doc := &moddefv1.ModDefDocument{
		DocId: "c", Version: "1",
		Devices: []*moddefv1.DeviceProfile{{
			DeviceId: "dev",
			Blocks: []*moddefv1.RegisterBlock{{
				Space: moddefv1.AddressSpace_HOLDING_REGISTER,
				Points: []*moddefv1.Point{{
					PointId: "blob", Access: moddefv1.AccessMode_READ_ONLY,
					StorageType: moddefv1.StorageType_BYTES_RAW,
					ValueType:   prim(moddefv1.PrimitiveType_BYTES),
					Mapping: &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER,
						Offset: 500, LengthWords: 300},
				}},
			}},
			Commands: []*moddefv1.Command{{
				CommandId: "xfer",
				Params: []*moddefv1.CommandParam{{
					Field: "input", StorageType: moddefv1.StorageType_BYTES_RAW,
					ValueType: prim(moddefv1.PrimitiveType_BYTES),
					Mapping: &moddefv1.Mapping{Space: moddefv1.AddressSpace_HOLDING_REGISTER,
						Offset: 0, LengthWords: 200},
					Required: true,
				}},
				Steps: []*moddefv1.CommandStep{
					{Name: "w", Step: &moddefv1.CommandStep_Write{Write: &moddefv1.WriteStep{
						Target: &moddefv1.WriteStep_Param{Param: "input"}}}},
					{Name: "r", Step: &moddefv1.CommandStep_Read{Read: &moddefv1.ReadStep{
						PointId: "blob", Into: "blob"}}},
				},
				Results: []*moddefv1.CommandResult{{Field: "blob", From: "blob"}},
			}},
		}},
	}
	m := newCmdMock()
	dev, err := New(doc, "dev", m)
	if err != nil {
		t.Fatal(err)
	}
	out, err := dev.RunCommand(context.Background(), "xfer",
		map[string]any{"input": make([]byte, 400)})
	if err != nil {
		t.Fatal(err)
	}
	// 200-word write in ≤123-word chunks: 123 + 77.
	if len(m.writes) != 2 || len(m.writes[0].vals) != 123 || len(m.writes[1].vals) != 77 {
		t.Errorf("write chunks = %d/%v, want 123+77", len(m.writes), chunkSizes(m.writes))
	}
	if m.writes[1].off != 123 {
		t.Errorf("second chunk offset = %d, want 123", m.writes[1].off)
	}
	// 300-word read chunked but reassembled: 600 bytes.
	if b, ok := out["blob"].([]byte); !ok || len(b) != 600 {
		t.Errorf("blob len = %d, want 600", len(out["blob"].([]byte)))
	}
}

func chunkSizes(ws []holdingWrite) []int {
	out := make([]int, len(ws))
	for i, w := range ws {
		out[i] = len(w.vals)
	}
	return out
}

func TestConditionOps(t *testing.T) {
	cases := []struct {
		c    *moddefv1.Condition
		raw  int64
		want bool
	}{
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_EQ, Value: 5}, 5, true},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_EQ, Value: 5}, 4, false},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_NE, Value: 5}, 4, true},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_NE, Value: 5}, 5, false},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_MASK, Mask: 0x0F, Value: 0x03}, 0xF3, true},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_MASK, Mask: 0x0F, Value: 0x03}, 0xF4, false},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_RANGE, Min: 10, Max: 20}, 15, true},
		{&moddefv1.Condition{Op: moddefv1.ConditionOp_RANGE, Min: 10, Max: 20}, 21, false},
		{nil, 0, false},
	}
	for i, tc := range cases {
		if got := conditionMet(tc.c, tc.raw); got != tc.want {
			t.Errorf("case %d: conditionMet = %v, want %v", i, got, tc.want)
		}
	}
}
