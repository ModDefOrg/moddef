// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ModDefOrg/moddef/go/client"
	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// memBus is an in-memory client.Transport whose writes are visible to reads.
type memBus struct {
	mu      sync.Mutex
	holding [256]uint16
	input   [256]uint16
	coils   [64]bool
	failAt  map[uint16]error // input-register offsets that fail
	writes  int
}

func (m *memBus) ReadHolding(_ context.Context, off, n uint16) ([]uint16, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]uint16(nil), m.holding[off:off+n]...), nil
}
func (m *memBus) ReadInput(_ context.Context, off, n uint16) ([]uint16, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.failAt[off]; err != nil {
		return nil, err
	}
	return append([]uint16(nil), m.input[off:off+n]...), nil
}
func (m *memBus) ReadCoils(_ context.Context, off, n uint16) ([]bool, error) {
	return append([]bool(nil), m.coils[off:off+n]...), nil
}
func (m *memBus) ReadDiscrete(_ context.Context, off, n uint16) ([]bool, error) {
	return make([]bool, n), nil
}
func (m *memBus) WriteHolding(_ context.Context, off uint16, v []uint16) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes++
	copy(m.holding[off:], v)
	return nil
}
func (m *memBus) WriteCoil(_ context.Context, off uint16, v bool) error {
	m.coils[off] = v
	return nil
}

func loadGolden(t *testing.T, name string) *moddefv1.ModDefDocument {
	t.Helper()
	doc, _, err := core.Load(filepath.Join("..", "..", "..", "fixtures", "golden", name, name+".moddef.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func newTestDash(t *testing.T, golden string, bus *memBus) *dashboard {
	t.Helper()
	doc := loadGolden(t, golden)
	dev, err := client.New(doc, "", bus)
	if err != nil {
		t.Fatal(err)
	}
	d := newDashboard(doc, dev, "Test", "mem unit 1", time.Second)
	d.setSize(120, 30)
	return d
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func typeText(d *dashboard, s string) {
	for _, r := range s {
		d.update(key(string(r)))
	}
}

// run executes cmd and returns the first message of type T it (or a batch it
// contains) produces. Commands that sleep (ticks) are never part of the
// batches under test.
func run[T tea.Msg](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	var zero T
	if cmd == nil {
		t.Fatalf("expected a command producing %T, got nil", zero)
	}
	switch msg := cmd().(type) {
	case T:
		return msg
	case tea.BatchMsg:
		for _, c := range msg {
			if c == nil {
				continue
			}
			if m, ok := c().(T); ok {
				return m
			}
		}
	}
	t.Fatalf("command did not produce %T", zero)
	return zero
}

func TestPartitionsPointsAndCommands(t *testing.T) {
	d := newTestDash(t, "commands", &memBus{})
	if len(d.readable) != 5 || len(d.writable) != 1 || len(d.cmds) != 1 {
		t.Fatalf("readable=%d writable=%d cmds=%d, want 5/1/1", len(d.readable), len(d.writable), len(d.cmds))
	}
	if d.writable[0].id != "control" {
		t.Fatalf("writable = %s", d.writable[0].id)
	}
}

func TestPollRendersValues(t *testing.T) {
	bus := &memBus{}
	f32 := math.Float32bits(230.5)
	bus.input[0], bus.input[1] = uint16(f32>>16), uint16(f32)
	bus.input[70] = 5000                          // 50.00 Hz
	bus.input[72], bus.input[73] = 0x0012, 0xD687 // 1234567 → 1234.567 kWh
	bus.input[80] = 2                             // FAULT
	d := newTestDash(t, "energy-meter", bus)

	res := run[pollResultMsg](t, d.init())
	if next := d.update(res); next == nil {
		t.Error("expected the next poll tick to be scheduled")
	}
	v := d.view()
	for _, want := range []string{"Electrical Measurements", "230.5", "50", "1234.567", "FAULT", "voltage L1-N", "● live"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q:\n%s", want, v)
		}
	}

	// A second cycle feeds the sparkline history.
	bus.input[70] = 5010
	d.update(run[pollResultMsg](t, d.startPoll()))
	if len(d.hist["frequency"]) != 2 {
		t.Errorf("frequency history = %v", d.hist["frequency"])
	}
}

func TestPointErrorShownAndDeadDeviceAbortsCycle(t *testing.T) {
	bus := &memBus{failAt: map[uint16]error{70: errors.New("illegal data address")}}
	d := newTestDash(t, "energy-meter", bus)
	d.update(run[pollResultMsg](t, d.init()))
	if d.errs["frequency"] == "" || d.values["status"] == nil {
		t.Fatalf("errs=%v values=%v", d.errs, d.values)
	}
	if !strings.Contains(d.view(), "1 point error(s)") {
		t.Error("status line should count point errors")
	}

	// Every read times out: the cycle stops early instead of waiting out all.
	timeout := timeoutErr{}
	bus.failAt = map[uint16]error{0: timeout, 70: timeout, 72: timeout, 80: timeout}
	res := run[pollResultMsg](t, d.startPoll())
	if res.abort == "" || len(res.errs) != consecutiveTimeoutsAbort {
		t.Fatalf("abort=%q errs=%d", res.abort, len(res.errs))
	}
	d.update(res)
	if !strings.Contains(d.view(), "no response") {
		t.Error("view should flag the unresponsive device")
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestPauseStopsTicks(t *testing.T) {
	d := newTestDash(t, "energy-meter", &memBus{})
	d.update(run[pollResultMsg](t, d.init()))
	gen := d.gen
	d.update(key("p"))
	if !d.paused || d.gen == gen {
		t.Fatal("p should pause and invalidate the pending tick")
	}
	if cmd := d.update(pollTickMsg{gen: gen}); cmd != nil {
		t.Error("stale tick started a poll while paused")
	}
	if !strings.Contains(d.view(), "paused") {
		t.Error("status should show paused")
	}
	if cmd := d.update(key("p")); cmd == nil {
		t.Error("resuming should start a poll")
	}
}

func TestWriteFlowRequiresConfirmation(t *testing.T) {
	bus := &memBus{}
	d := newTestDash(t, "commands", bus)
	d.update(key("2")) // Controls
	d.update(key("enter"))
	if d.ov != ovWriteInput {
		t.Fatalf("overlay = %v, want write input", d.ov)
	}
	typeText(d, "abc")
	d.update(key("enter"))
	if d.ov != ovWriteInput || !strings.Contains(d.view(), "not an integer") {
		t.Fatalf("bad input should stay in the form with an error:\n%s", d.view())
	}
	d.write.input.SetValue("1")
	d.update(key("enter"))
	if d.ov != ovWriteConfirm || !strings.Contains(d.view(), `Write 1 to "Control"?`) {
		t.Fatalf("expected confirmation:\n%s", d.view())
	}
	if bus.writes != 0 {
		t.Fatal("wrote before confirmation")
	}
	done := run[writeDoneMsg](t, d.update(key("y")))
	d.update(done)
	if done.err != nil || bus.holding[10] != 1 {
		t.Fatalf("write err=%v holding[10]=%d", done.err, bus.holding[10])
	}
	if !strings.Contains(d.view(), "wrote Control = 1") {
		t.Errorf("missing success note:\n%s", d.view())
	}
}

func TestWriteCancel(t *testing.T) {
	bus := &memBus{}
	d := newTestDash(t, "commands", bus)
	d.update(key("2"))
	d.update(key("enter"))
	d.write.input.SetValue("1")
	d.update(key("enter"))
	d.update(key("esc"))
	if d.ov != ovNone || bus.writes != 0 {
		t.Fatalf("esc at confirmation should cancel (ov=%v writes=%d)", d.ov, bus.writes)
	}
}

func TestCommandFlow(t *testing.T) {
	bus := &memBus{}
	bus.holding[13] = 150 // progress in the finished band
	bus.holding[20] = 2   // result_length
	bus.holding[21], bus.holding[22] = 0xCAFE, 0xF00D
	d := newTestDash(t, "commands", bus)

	d.update(key("3"))
	d.update(key("enter"))
	if d.ov != ovCmdForm {
		t.Fatalf("overlay = %v, want command form", d.ov)
	}
	typeText(d, "deadbeef") // payload (optional)
	d.update(key("tab"))
	d.update(key("enter"))
	if !strings.Contains(d.view(), "mode is required") {
		t.Fatalf("required param not enforced:\n%s", d.view())
	}
	typeText(d, "7")
	d.update(key("enter"))
	if d.ov != ovCmdConfirm || !strings.Contains(d.view(), `Run "Run Job"?`) {
		t.Fatalf("expected confirmation:\n%s", d.view())
	}
	done := run[cmdDoneMsg](t, d.update(key("y")))
	if d.ov != ovCmdRunning {
		t.Fatalf("overlay = %v while running", d.ov)
	}
	d.update(done)
	if done.err != nil {
		t.Fatal(done.err)
	}
	if bus.holding[5] != 7 || bus.holding[0] != 0xDEAD || bus.holding[10] != 1 {
		t.Fatalf("mode=%d payload0=%04x control=%d", bus.holding[5], bus.holding[0], bus.holding[10])
	}
	v := d.view()
	for _, want := range []string{"✓ finished", "ca fe f0 0d", "length"} {
		if !strings.Contains(v, want) {
			t.Errorf("result view missing %q:\n%s", want, v)
		}
	}
	d.update(key("x"))
	if d.ov != ovNone {
		t.Error("any key should close the result")
	}
}

func TestFilterNarrowsRows(t *testing.T) {
	d := newTestDash(t, "energy-meter", &memBus{})
	d.update(key("/"))
	typeText(d, "energy")
	d.update(key("enter"))
	rows := d.visibleRows()
	if len(rows) != 1 || rows[0].id != "energy_import" {
		t.Fatalf("filtered rows = %v", rows)
	}
	d.update(key("esc"))
	if len(d.visibleRows()) != 4 {
		t.Error("esc should clear the filter")
	}
}

func TestDetailOverlay(t *testing.T) {
	d := newTestDash(t, "energy-meter", &memBus{})
	d.update(key("down"))
	d.update(key("enter"))
	v := d.view()
	for _, want := range []string{"Frequency", "INPUT_REGISTER offset 70", "1/100"} {
		if !strings.Contains(v, want) {
			t.Errorf("detail missing %q:\n%s", want, v)
		}
	}
}
