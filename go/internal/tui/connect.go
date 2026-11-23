// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"github.com/ModDefOrg/moddef/go/transport/modbus"
)

var (
	baudRates = []uint{2400, 4800, 9600, 19200, 38400, 57600, 115200}
	parities  = []string{"none", "even", "odd"}
	stopBits  = []uint{1, 2}
)

const minInterval = 250 * time.Millisecond

type field int

const (
	fTransport field = iota
	fPort
	fBaud
	fParity
	fStop
	fAddr
	fUnit
	fTimeout
	fInterval
)

var fieldLabels = map[field]string{
	fTransport: "Transport", fPort: "Port", fBaud: "Baud", fParity: "Parity", fStop: "Stop bits",
	fAddr: "Address", fUnit: "Unit id", fTimeout: "Timeout ms", fInterval: "Poll ms",
}

type connResultMsg struct {
	tr       *modbus.Transport
	interval time.Duration
	err      error
}

type connectForm struct {
	prof  *moddefv1.DeviceProfile
	mode  modbus.Mode
	ports []string
	portI int

	port, addr, unit, timeout, interval textinput.Model
	baudI, parityI, stopI               int

	focus      int
	err        string
	connecting bool
	spin       spinner.Model
}

func newInput(v string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetValue(v)
	ti.CharLimit = 256
	ti.Width = 40
	return ti
}

func supports(p *moddefv1.DeviceProfile, t moddefv1.Transport) bool {
	return slices.Contains(p.GetSupportedTransports(), t)
}

func newConnectForm(p *moddefv1.DeviceProfile, pre modbus.Config, interval time.Duration) connectForm {
	f := connectForm{prof: p, ports: modbus.ListSerialPorts(), spin: spinner.New(spinner.WithSpinner(spinner.MiniDot))}

	f.mode = pre.Mode
	if f.mode == "" {
		rtu, tcp := supports(p, moddefv1.Transport_MODBUS_RTU), supports(p, moddefv1.Transport_MODBUS_TCP)
		switch {
		case tcp && !rtu:
			f.mode = modbus.TCP
		case rtu && !tcp:
			f.mode = modbus.RTU
		case len(f.ports) > 0:
			f.mode = modbus.RTU
		default:
			f.mode = modbus.TCP
		}
	}

	port := pre.Port
	if port == "" && len(f.ports) > 0 {
		port = f.ports[0]
	}
	f.portI = max(slices.Index(f.ports, port), 0)
	f.port = newInput(port)
	f.addr = newInput(pre.Addr)
	f.addr.Placeholder = "host[:502]"

	unit := uint32(pre.UnitID)
	if unit == 0 {
		unit = p.GetDefaultUnitId()
	}
	if unit == 0 {
		unit = 1
	}
	f.unit = newInput(strconv.Itoa(int(unit)))

	timeout := pre.Timeout
	if timeout <= 0 {
		timeout = time.Second
	}
	f.timeout = newInput(strconv.Itoa(int(timeout / time.Millisecond)))
	if interval <= 0 {
		interval = time.Second
	}
	f.interval = newInput(strconv.Itoa(int(interval / time.Millisecond)))

	f.baudI = slices.Index(baudRates, pre.Baud)
	if f.baudI < 0 {
		f.baudI = slices.Index(baudRates, 9600)
	}
	f.parityI = max(slices.Index(parities, strings.ToLower(pre.Parity)), 0)
	f.stopI = max(slices.Index(stopBits, pre.StopBits), 0)
	f.syncFocus()
	return f
}

func (f *connectForm) visible() []field {
	if f.mode == modbus.TCP {
		return []field{fTransport, fAddr, fUnit, fTimeout, fInterval}
	}
	return []field{fTransport, fPort, fBaud, fParity, fStop, fUnit, fTimeout, fInterval}
}

func (f *connectForm) current() field { return f.visible()[f.focus] }

func (f *connectForm) input(fd field) *textinput.Model {
	switch fd {
	case fPort:
		return &f.port
	case fAddr:
		return &f.addr
	case fUnit:
		return &f.unit
	case fTimeout:
		return &f.timeout
	case fInterval:
		return &f.interval
	}
	return nil
}

// syncFocus focuses the text input under the cursor and blurs the rest.
func (f *connectForm) syncFocus() {
	for _, fd := range []field{fPort, fAddr, fUnit, fTimeout, fInterval} {
		f.input(fd).Blur()
	}
	if in := f.input(f.current()); in != nil {
		in.Focus()
		in.CursorEnd()
	}
}

func cycle(i, n, d int) int { return ((i+d)%n + n) % n }

// config validates the form into a transport config and poll interval.
func (f *connectForm) config() (modbus.Config, time.Duration, error) {
	num := func(in textinput.Model, name string, lo, hi int) (int, error) {
		n, err := strconv.Atoi(strings.TrimSpace(in.Value()))
		if err != nil || n < lo || n > hi {
			return 0, fmt.Errorf("%s must be %d–%d", name, lo, hi)
		}
		return n, nil
	}
	unit, err := num(f.unit, "unit id", 0, 247)
	if err != nil {
		return modbus.Config{}, 0, err
	}
	timeout, err := num(f.timeout, "timeout", 50, 60000)
	if err != nil {
		return modbus.Config{}, 0, err
	}
	interval, err := num(f.interval, "poll interval", int(minInterval/time.Millisecond), 3600000)
	if err != nil {
		return modbus.Config{}, 0, err
	}
	cfg := modbus.Config{Mode: f.mode, UnitID: uint8(unit), Timeout: time.Duration(timeout) * time.Millisecond}
	if f.mode == modbus.TCP {
		cfg.Addr = strings.TrimSpace(f.addr.Value())
		if cfg.Addr == "" {
			return cfg, 0, fmt.Errorf("address is required")
		}
	} else {
		cfg.Port = strings.TrimSpace(f.port.Value())
		if cfg.Port == "" {
			return cfg, 0, fmt.Errorf("serial port is required")
		}
		cfg.Baud, cfg.Parity, cfg.StopBits = baudRates[f.baudI], parities[f.parityI], stopBits[f.stopI]
	}
	return cfg, time.Duration(interval) * time.Millisecond, nil
}

// submit validates and starts connecting in the background.
func (f *connectForm) submit() tea.Cmd {
	cfg, interval, err := f.config()
	if err != nil {
		f.err = err.Error()
		return nil
	}
	f.err, f.connecting = "", true
	open := func() tea.Msg {
		tr, err := modbus.Open(cfg)
		return connResultMsg{tr: tr, interval: interval, err: err}
	}
	return tea.Batch(open, f.spin.Tick)
}

// update handles one message; back reports that the user left the form.
func (f connectForm) update(msg tea.Msg) (connectForm, tea.Cmd, bool) {
	if f.connecting {
		if _, ok := msg.(spinner.TickMsg); ok {
			var cmd tea.Cmd
			f.spin, cmd = f.spin.Update(msg)
			return f, cmd, false
		}
		return f, nil, false
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return f, nil, false
	}
	cur := f.current()
	switch k.String() {
	case "esc":
		return f, nil, true
	case "enter":
		return f, f.submit(), false
	case "up", "shift+tab":
		f.focus = cycle(f.focus, len(f.visible()), -1)
		f.syncFocus()
		return f, nil, false
	case "down", "tab":
		f.focus = cycle(f.focus, len(f.visible()), 1)
		f.syncFocus()
		return f, nil, false
	case "left", "right":
		d := 1
		if k.String() == "left" {
			d = -1
		}
		switch cur {
		case fTransport:
			if f.mode == modbus.RTU {
				f.mode = modbus.TCP
			} else {
				f.mode = modbus.RTU
			}
			f.focus = 0
			f.syncFocus()
			return f, nil, false
		case fBaud:
			f.baudI = cycle(f.baudI, len(baudRates), d)
			return f, nil, false
		case fParity:
			f.parityI = cycle(f.parityI, len(parities), d)
			return f, nil, false
		case fStop:
			f.stopI = cycle(f.stopI, len(stopBits), d)
			return f, nil, false
		case fPort:
			if len(f.ports) > 0 {
				f.portI = cycle(f.portI, len(f.ports), d)
				f.port.SetValue(f.ports[f.portI])
				f.port.CursorEnd()
				return f, nil, false
			}
		}
	}
	if in := f.input(cur); in != nil {
		var cmd tea.Cmd
		*in, cmd = in.Update(msg)
		return f, cmd, false
	}
	return f, nil, false
}

func (f connectForm) view(width int) string {
	var b strings.Builder
	name := strings.TrimSpace(f.prof.GetVendor() + " " + f.prof.GetModel())
	b.WriteString(stTitle.Render("Connect to "+name) + stMuted.Render("  ("+f.prof.GetDeviceId()+")") + "\n")
	var ts []string
	for _, t := range f.prof.GetSupportedTransports() {
		ts = append(ts, t.String())
	}
	if len(ts) > 0 {
		b.WriteString(stMuted.Render("Supports "+strings.Join(ts, ", ")) + "\n")
	}
	b.WriteString("\n")

	choice := func(s string, focused bool) string {
		if focused {
			return stSel.Render("‹ " + s + " ›")
		}
		return "  " + s
	}
	for i, fd := range f.visible() {
		focused := i == f.focus
		marker := "  "
		if focused {
			marker = stTitle.Render("▸ ")
		}
		var val string
		switch fd {
		case fTransport:
			t := "RTU serial"
			if f.mode == modbus.TCP {
				t = "TCP"
			}
			val = choice(t, focused)
		case fBaud:
			val = choice(strconv.Itoa(int(baudRates[f.baudI])), focused)
		case fParity:
			val = choice(parities[f.parityI], focused)
		case fStop:
			val = choice(strconv.Itoa(int(stopBits[f.stopI])), focused)
		default:
			val = "  " + f.input(fd).View()
			if fd == fPort {
				switch {
				case len(f.ports) == 0:
					val += stMuted.Render("  no serial ports detected — type a path")
				case focused:
					val += stMuted.Render(fmt.Sprintf("  ←/→ %d of %d detected", f.portI+1, len(f.ports)))
				}
			}
		}
		b.WriteString(marker + stLabel.Render(fieldLabels[fd]) + val + "\n")
	}
	b.WriteString("\n")
	switch {
	case f.connecting:
		b.WriteString(f.spin.View() + " connecting…\n")
	case f.err != "":
		b.WriteString(stErr.Render("⚠ "+f.err) + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString("\n" + keyHelp("enter", "connect", "↑/↓", "move", "←/→", "change", "esc", "back", "ctrl+c", "quit"))
	return lipgloss.NewStyle().Padding(1, 2).MaxWidth(max(width, 40)).Render(b.String())
}
