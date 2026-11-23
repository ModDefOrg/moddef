// SPDX-License-Identifier: Apache-2.0

package modbus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	mb "github.com/simonvetter/modbus"

	"github.com/ModDefOrg/moddef/go/client"
	"github.com/ModDefOrg/moddef/go/core"
)

// image is an in-memory Modbus server register map that records write
// requests so tests can tell FC06 from FC16 and see PDU chunking.
type image struct {
	mu       sync.Mutex
	holding  [1024]uint16
	input    [1024]uint16
	coils    [64]bool
	discrete [64]bool
	writes   []mb.HoldingRegistersRequest
	unitIDs  []uint8
}

func (im *image) HandleCoils(r *mb.CoilsRequest) ([]bool, error) {
	im.mu.Lock()
	defer im.mu.Unlock()
	if int(r.Addr)+int(r.Quantity) > len(im.coils) {
		return nil, mb.ErrIllegalDataAddress
	}
	if r.IsWrite {
		copy(im.coils[r.Addr:], r.Args)
		return nil, nil
	}
	return append([]bool(nil), im.coils[r.Addr:r.Addr+r.Quantity]...), nil
}

func (im *image) HandleDiscreteInputs(r *mb.DiscreteInputsRequest) ([]bool, error) {
	im.mu.Lock()
	defer im.mu.Unlock()
	if int(r.Addr)+int(r.Quantity) > len(im.discrete) {
		return nil, mb.ErrIllegalDataAddress
	}
	return append([]bool(nil), im.discrete[r.Addr:r.Addr+r.Quantity]...), nil
}

func (im *image) HandleHoldingRegisters(r *mb.HoldingRegistersRequest) ([]uint16, error) {
	im.mu.Lock()
	defer im.mu.Unlock()
	im.unitIDs = append(im.unitIDs, r.UnitId)
	if int(r.Addr)+int(r.Quantity) > len(im.holding) {
		return nil, mb.ErrIllegalDataAddress
	}
	if r.IsWrite {
		im.writes = append(im.writes, *r)
		copy(im.holding[r.Addr:], r.Args)
		return nil, nil
	}
	return append([]uint16(nil), im.holding[r.Addr:r.Addr+r.Quantity]...), nil
}

func (im *image) HandleInputRegisters(r *mb.InputRegistersRequest) ([]uint16, error) {
	im.mu.Lock()
	defer im.mu.Unlock()
	if int(r.Addr)+int(r.Quantity) > len(im.input) {
		return nil, mb.ErrIllegalDataAddress
	}
	return append([]uint16(nil), im.input[r.Addr:r.Addr+r.Quantity]...), nil
}

// serve starts a Modbus TCP server over im on a free localhost port and
// returns a Transport connected to it with the given unit id.
func serve(t *testing.T, im *image, unit uint8) *Transport {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	srv, err := mb.NewServer(&mb.ServerConfiguration{
		URL: "tcp://" + addr, Timeout: 5 * time.Second, MaxClients: 4,
		Logger: log.New(io.Discard, "", 0),
	}, im)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Stop() })
	tr, err := Open(Config{Mode: TCP, Addr: addr, UnitID: unit, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tr.Close() })
	return tr
}

func TestReadsAllSpaces(t *testing.T) {
	im := &image{}
	im.holding[10], im.holding[11] = 0x1234, 0xABCD
	im.input[3] = 42
	im.coils[2] = true
	im.discrete[5] = true
	tr := serve(t, im, 7)
	ctx := context.Background()

	h, err := tr.ReadHolding(ctx, 10, 2)
	if err != nil || len(h) != 2 || h[0] != 0x1234 || h[1] != 0xABCD {
		t.Fatalf("ReadHolding = %v, %v", h, err)
	}
	in, err := tr.ReadInput(ctx, 3, 1)
	if err != nil || in[0] != 42 {
		t.Fatalf("ReadInput = %v, %v", in, err)
	}
	c, err := tr.ReadCoils(ctx, 2, 1)
	if err != nil || !c[0] {
		t.Fatalf("ReadCoils = %v, %v", c, err)
	}
	d, err := tr.ReadDiscrete(ctx, 5, 1)
	if err != nil || !d[0] {
		t.Fatalf("ReadDiscrete = %v, %v", d, err)
	}
	if im.unitIDs[0] != 7 {
		t.Fatalf("unit id on the wire = %d, want 7", im.unitIDs[0])
	}
}

func TestChunkedRead(t *testing.T) {
	im := &image{}
	for i := range 300 {
		im.holding[100+i] = uint16(i)
	}
	tr := serve(t, im, 1)
	got, err := tr.ReadHolding(context.Background(), 100, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 300 {
		t.Fatalf("len = %d, want 300", len(got))
	}
	for i, v := range got {
		if v != uint16(i) {
			t.Fatalf("word %d = %d", i, v)
		}
	}
}

func TestWritesSingleMultiAndChunked(t *testing.T) {
	im := &image{}
	tr := serve(t, im, 1)
	ctx := context.Background()

	if err := tr.WriteHolding(ctx, 5, []uint16{9}); err != nil {
		t.Fatal(err)
	}
	if err := tr.WriteHolding(ctx, 20, []uint16{1, 2}); err != nil {
		t.Fatal(err)
	}
	big := make([]uint16, 200)
	for i := range big {
		big[i] = uint16(1000 + i)
	}
	if err := tr.WriteHolding(ctx, 300, big); err != nil {
		t.Fatal(err)
	}
	if err := tr.WriteCoil(ctx, 3, true); err != nil {
		t.Fatal(err)
	}

	var qty []uint16
	for _, w := range im.writes {
		qty = append(qty, w.Quantity)
	}
	want := []uint16{1, 2, 123, 77}
	if len(qty) != len(want) {
		t.Fatalf("write requests = %v, want %v", qty, want)
	}
	for i := range want {
		if qty[i] != want[i] {
			t.Fatalf("write requests = %v, want %v", qty, want)
		}
	}
	if im.holding[5] != 9 || im.holding[21] != 2 || im.holding[499] != 1199 || !im.coils[3] {
		t.Fatalf("image not updated: h5=%d h21=%d h499=%d c3=%v",
			im.holding[5], im.holding[21], im.holding[499], im.coils[3])
	}
}

func TestExceptionIsError(t *testing.T) {
	tr := serve(t, &image{}, 1)
	_, err := tr.ReadHolding(context.Background(), 1020, 10)
	if !errors.Is(err, mb.ErrIllegalDataAddress) {
		t.Fatalf("err = %v, want illegal data address", err)
	}
}

func TestCanceledContext(t *testing.T) {
	tr := serve(t, &image{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tr.ReadHolding(ctx, 0, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestConfigValidation(t *testing.T) {
	for _, c := range []Config{
		{Mode: RTU},
		{Mode: TCP},
		{Mode: "udp", Addr: "x"},
		{Mode: RTU, Port: "/dev/null", Parity: "mark"},
	} {
		if _, err := Open(c); err == nil {
			t.Errorf("Open(%+v) succeeded, want error", c)
		}
	}
}

func TestConfigString(t *testing.T) {
	rtu := Config{Mode: RTU, Port: "/dev/ttyUSB0", Baud: 9600, Parity: "even", UnitID: 3}
	if got := rtu.String(); got != "/dev/ttyUSB0 9600 8E1 unit 3" {
		t.Errorf("rtu String() = %q", got)
	}
	tcp := Config{Mode: TCP, Addr: "10.0.0.5", UnitID: 1}
	if got := tcp.String(); got != "10.0.0.5:502 unit 1" {
		t.Errorf("tcp String() = %q", got)
	}
}

// TestDeviceCommandOverTCP runs the golden §11.7 command fixture end to end:
// client.Device over this transport against a live TCP server.
func TestDeviceCommandOverTCP(t *testing.T) {
	doc, _, err := core.Load(filepath.Join("..", "..", "..", "fixtures", "golden", "commands", "commands.moddef.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	im := &image{}
	im.holding[13] = 150 // progress inside the finished band
	im.holding[20] = 3   // result_length (words)
	im.holding[21], im.holding[22], im.holding[23] = 0x0102, 0x0304, 0x0506
	tr := serve(t, im, 1)

	dev, err := client.New(doc, "", tr)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if v, err := dev.ReadPoint(ctx, "progress"); err != nil || v != uint64(150) {
		t.Fatalf("ReadPoint(progress) = %v (%T), %v", v, v, err)
	}
	out, err := dev.RunCommand(ctx, "run_job", map[string]any{
		"payload": []byte{0xDE, 0xAD, 0xBE, 0xEF},
		"mode":    int64(7),
	})
	if err != nil {
		t.Fatal(err)
	}
	if im.holding[5] != 7 || im.holding[10] != 1 {
		t.Fatalf("mode=%d control=%d, want 7 and 1", im.holding[5], im.holding[10])
	}
	if im.holding[0] != 0xDEAD || im.holding[1] != 0xBEEF {
		t.Fatalf("payload words = %04x %04x", im.holding[0], im.holding[1])
	}
	data, ok := out["data"].([]byte)
	if !ok || !bytes.Equal(data, []byte{1, 2, 3, 4, 5, 6}) {
		t.Fatalf("result data = %v (%T)", out["data"], out["data"])
	}
}

func TestIsTimeout(t *testing.T) {
	if !IsTimeout(mb.ErrRequestTimedOut) || !IsTimeout(fmt.Errorf("wrapped: %w", mb.ErrRequestTimedOut)) {
		t.Error("ErrRequestTimedOut not detected")
	}
	if IsTimeout(mb.ErrIllegalDataAddress) || IsTimeout(nil) {
		t.Error("non-timeout reported as timeout")
	}
}
