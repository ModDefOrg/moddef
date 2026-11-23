// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ModDefOrg/moddef/go/registry"
)

// Regression: a resize before any picker exists must not touch the zero
// list.Model (it panics in SetSize).
func TestRootResizeWithFileArg(t *testing.T) {
	m := newModel(Options{Doc: loadGolden(t, "energy-meter"), DocLabel: "energy-meter.moddef.yaml"})
	if m.screen != scrConnect {
		t.Fatalf("screen = %v, want connect form", m.screen)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	v := m.View()
	for _, want := range []string{"Connect to Example Corp EM-1000", "Unit id", "Poll ms"} {
		if !strings.Contains(v, want) {
			t.Errorf("connect view missing %q:\n%s", want, v)
		}
	}
}

func TestRootPickerToConnect(t *testing.T) {
	dir := t.TempDir()
	golden, err := filepath.Abs(filepath.Join("..", "..", "..", "fixtures", "golden", "energy-meter", "energy-meter.moddef.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	idx := "version: 1\ndevices:\n- vendor: Example Corp\n  model: EM-1000\n  category: energy-meter\n  doc_id: example.energy-meter\n  profile: " + golden + "\n  transports: [MODBUS_TCP]\n  points: 4\n  status: test\n"
	if err := os.WriteFile(filepath.Join(dir, registry.FileName), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := registry.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(Options{Registry: entries})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if !strings.Contains(m.View(), "EM-1000 (TCP only)") {
		t.Fatalf("picker view:\n%s", m.View())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != scrConnect || m.prof.GetDeviceId() != "example-meter" {
		t.Fatalf("screen=%v prof=%v", m.screen, m.prof.GetDeviceId())
	}
	// esc returns to the picker.
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != scrPicker {
		t.Fatalf("esc from connect: screen = %v", m.screen)
	}
}

func TestConnectFormValidation(t *testing.T) {
	m := newModel(Options{Doc: loadGolden(t, "energy-meter")})
	m.form.mode = "tcp"
	m.form.focus = 0
	m.form.addr.SetValue("")
	if cmd := m.form.submit(); cmd != nil || !strings.Contains(m.form.err, "address is required") {
		t.Fatalf("err=%q", m.form.err)
	}
	m.form.addr.SetValue("127.0.0.1")
	m.form.unit.SetValue("300")
	if cmd := m.form.submit(); cmd != nil || !strings.Contains(m.form.err, "unit id") {
		t.Fatalf("err=%q", m.form.err)
	}
}

// Regression: quitting from the dashboard closes it, and the final frame
// Bubble Tea renders after tea.Quit must not touch the closed dashboard.
func TestRootQuitFromDashboard(t *testing.T) {
	for _, quit := range []tea.Msg{quitMsg{}, tea.KeyMsg{Type: tea.KeyCtrlC}} {
		m := newModel(Options{Doc: loadGolden(t, "energy-meter")})
		m.dash = newTestDash(t, "energy-meter", &memBus{})
		m.screen = scrDash
		_, cmd := m.Update(quit)
		if cmd == nil {
			t.Fatalf("%T: expected tea.Quit", quit)
		}
		_ = m.View() // must not panic
		if m.dash != nil {
			t.Errorf("%T: dashboard not closed", quit)
		}
	}
}
