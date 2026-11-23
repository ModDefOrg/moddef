// SPDX-License-Identifier: Apache-2.0

// Package tui is the `moddef tui` terminal live dashboard: pick a profile,
// connect over Modbus RTU or TCP, watch decoded values, write points and run
// §11.7 commands. It mirrors moddef.org/tools/live-dashboard.
package tui

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/ModDefOrg/moddef/go/client"
	"github.com/ModDefOrg/moddef/go/core"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"github.com/ModDefOrg/moddef/go/registry"
	"github.com/ModDefOrg/moddef/go/transport/modbus"
)

// Options configures a TUI session. Either Doc or Registry must be set.
type Options struct {
	Doc      *moddefv1.ModDefDocument // preloaded profile (skips the picker)
	DocLabel string                   // shown in the header, e.g. the file name
	Registry []registry.Entry         // picker entries when Doc is nil
	DeviceID string                   // preselect a device profile in Doc

	Conn      modbus.Config // connection prefill (Mode "" = choose in form)
	AutoStart bool          // connect immediately with Conn (skip the form)
	Interval  time.Duration // poll interval prefill
}

// Run starts the TUI and blocks until the user quits.
func Run(opts Options) error {
	if opts.Doc == nil && len(opts.Registry) == 0 {
		return fmt.Errorf("no profile: pass a .moddef file or a registry")
	}
	m := newModel(opts)
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	m.close()
	return err
}

type screen int

const (
	scrPicker screen = iota
	scrDevice
	scrConnect
	scrDash
)

type model struct {
	opts          Options
	screen        screen
	width, height int

	// Lists exist only when their screen is reachable; a zero list.Model
	// panics on SetSize.
	picker, devPicker       list.Model
	hasPicker, hasDevPicker bool

	doc      *moddefv1.ModDefDocument
	docLabel string
	prof     *moddefv1.DeviceProfile

	form     connectForm
	dash     *dashboard
	tr       io.Closer
	quitting bool // Bubble Tea renders once more after tea.Quit
}

// entryItem adapts a registry entry to the picker list.
type entryItem registry.Entry

func (e entryItem) Title() string {
	t := e.Vendor + " " + e.Model
	if !registry.Entry(e).RTUCapable() {
		t += " (TCP only)"
	}
	return t
}

func (e entryItem) Description() string {
	return fmt.Sprintf("%s · %s · %d points · %s", registry.CategoryLabel(e.Category), e.DocID, e.Points, e.Status)
}

func (e entryItem) FilterValue() string {
	return strings.Join([]string{e.Vendor, e.Model, e.DocID, e.Category}, " ")
}

type deviceItem struct{ p *moddefv1.DeviceProfile }

func (d deviceItem) Title() string { return strings.TrimSpace(d.p.GetVendor() + " " + d.p.GetModel()) }
func (d deviceItem) Description() string {
	n := 0
	for _, b := range d.p.GetBlocks() {
		n += len(b.GetPoints())
	}
	return fmt.Sprintf("%s · %d points · %d commands", d.p.GetDeviceId(), n, len(d.p.GetCommands()))
}
func (d deviceItem) FilterValue() string { return d.p.GetDeviceId() + " " + d.Title() }

func newList(title string, items []list.Item) list.Model {
	l := list.New(items, list.NewDefaultDelegate(), 80, 20)
	l.Title = title
	l.Styles.Title = stTitle
	l.SetShowStatusBar(true)
	return l
}

func newModel(opts Options) *model {
	m := &model{opts: opts}
	if opts.Doc != nil {
		m.screen = m.useDoc(opts.Doc, opts.DocLabel, opts.DeviceID)
		return m
	}
	entries := append([]registry.Entry(nil), opts.Registry...)
	registry.Sort(entries)
	items := make([]list.Item, len(entries))
	for i, e := range entries {
		items[i] = entryItem(e)
	}
	m.picker, m.hasPicker = newList("Pick a device profile", items), true
	m.screen = scrPicker
	return m
}

// useDoc selects a loaded document and returns the next screen: the device
// picker when it has several profiles, else the connect form.
func (m *model) useDoc(doc *moddefv1.ModDefDocument, label, deviceID string) screen {
	m.doc, m.docLabel = doc, label
	devs := doc.GetDevices()
	for _, d := range devs {
		if deviceID != "" && d.GetDeviceId() == deviceID {
			return m.useProfile(d)
		}
	}
	if len(devs) == 1 {
		return m.useProfile(devs[0])
	}
	items := make([]list.Item, len(devs))
	for i, d := range devs {
		items[i] = deviceItem{d}
	}
	m.devPicker, m.hasDevPicker = newList(fmt.Sprintf("%s — pick a device", label), items), true
	if m.width > 0 && m.height > 0 {
		m.devPicker.SetSize(m.width, m.height)
	}
	return scrDevice
}

func (m *model) useProfile(p *moddefv1.DeviceProfile) screen {
	m.prof = p
	m.form = newConnectForm(p, m.opts.Conn, m.opts.Interval)
	return scrConnect
}

func (m *model) Init() tea.Cmd {
	if m.screen == scrConnect && m.opts.AutoStart {
		m.opts.AutoStart = false
		return m.form.submit()
	}
	return nil
}

func (m *model) close() {
	if m.dash != nil {
		m.dash.stop()
		m.dash = nil
	}
	if m.tr != nil {
		m.tr.Close()
		m.tr = nil
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.hasPicker {
			m.picker.SetSize(msg.Width, msg.Height)
		}
		if m.hasDevPicker {
			m.devPicker.SetSize(msg.Width, msg.Height)
		}
		if m.dash != nil {
			m.dash.setSize(msg.Width, msg.Height)
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.close()
			m.quitting = true
			return m, tea.Quit
		}
	case connResultMsg:
		return m, m.connected(msg)
	case disconnectMsg:
		m.close()
		m.screen = scrConnect
		if msg.reconnect {
			return m, m.form.submit()
		}
		return m, nil
	case quitMsg:
		m.close()
		m.quitting = true
		return m, tea.Quit
	}

	switch m.screen {
	case scrPicker:
		return m, m.updatePicker(msg)
	case scrDevice:
		return m, m.updateDevicePicker(msg)
	case scrConnect:
		var cmd tea.Cmd
		var back bool
		m.form, cmd, back = m.form.update(msg)
		if back {
			m.screen = m.backFromConnect()
		}
		return m, cmd
	case scrDash:
		return m, m.dash.update(msg)
	}
	return m, nil
}

func (m *model) backFromConnect() screen {
	switch {
	case len(m.doc.GetDevices()) > 1:
		return scrDevice
	case m.opts.Doc == nil:
		return scrPicker
	}
	return scrConnect
}

func (m *model) updatePicker(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok && !m.picker.SettingFilter() {
		switch k.String() {
		case "q":
			return tea.Quit
		case "enter":
			it, ok := m.picker.SelectedItem().(entryItem)
			if !ok {
				return nil
			}
			doc, _, err := core.Load(it.Profile)
			if err != nil {
				return m.picker.NewStatusMessage(stErr.Render("load: " + err.Error()))
			}
			if len(doc.GetDevices()) == 0 {
				return m.picker.NewStatusMessage(stErr.Render(it.DocID + " has no device profiles"))
			}
			m.screen = m.useDoc(doc, it.DocID, "")
			return nil
		}
	}
	var cmd tea.Cmd
	m.picker, cmd = m.picker.Update(msg)
	return cmd
}

func (m *model) updateDevicePicker(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok && !m.devPicker.SettingFilter() {
		switch k.String() {
		case "enter":
			if it, ok := m.devPicker.SelectedItem().(deviceItem); ok {
				m.screen = m.useProfile(it.p)
			}
			return nil
		case "esc":
			if m.opts.Doc == nil {
				m.screen = scrPicker
				return nil
			}
		case "q":
			return tea.Quit
		}
	}
	var cmd tea.Cmd
	m.devPicker, cmd = m.devPicker.Update(msg)
	return cmd
}

func (m *model) connected(msg connResultMsg) tea.Cmd {
	m.form.connecting = false
	if msg.err != nil {
		m.form.err = msg.err.Error()
		return nil
	}
	dev, err := client.New(m.doc, m.prof.GetDeviceId(), msg.tr)
	if err != nil {
		msg.tr.Close()
		m.form.err = err.Error()
		return nil
	}
	m.tr = msg.tr
	m.form.err = ""
	title := strings.TrimSpace(m.prof.GetVendor()+" "+m.prof.GetModel()) + " · " + m.docLabel
	m.dash = newDashboard(m.doc, dev, title, msg.tr.Config().String(), msg.interval)
	m.dash.setSize(m.width, m.height)
	m.screen = scrDash
	return m.dash.init()
}

func (m *model) View() string {
	if m.quitting {
		return ""
	}
	switch m.screen {
	case scrPicker:
		return m.picker.View()
	case scrDevice:
		return m.devPicker.View()
	case scrConnect:
		return m.form.view(m.width)
	case scrDash:
		if m.dash != nil {
			return m.dash.view()
		}
	}
	return ""
}
