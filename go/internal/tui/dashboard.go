// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ModDefOrg/moddef/go/client"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
	"github.com/ModDefOrg/moddef/go/transport/modbus"
)

type tab int

const (
	tabValues tab = iota
	tabControls
	tabCommands
	numTabs
)

var tabNames = [numTabs]string{"Values", "Controls", "Commands"}

type overlay int

const (
	ovNone overlay = iota
	ovHelp
	ovDetail
	ovWriteInput
	ovWriteConfirm
	ovCmdForm
	ovCmdConfirm
	ovCmdRunning
	ovCmdResult
)

// Requests issued outside the poll loop (writes, single re-reads) get this
// long before they give up.
const opTimeout = 15 * time.Second

// consecutiveTimeoutsAbort ends a poll cycle early when this many reads in a
// row time out before any read succeeded: the device is not answering, and
// waiting out every point's timeout would freeze the cycle for minutes.
const consecutiveTimeoutsAbort = 3

// row is one point shown on the Values or Controls tab.
type row struct {
	id, name, unit, block, tag string
	p                          *moddefv1.Point
	blk                        *moddefv1.RegisterBlock
}

func (r row) matches(q string) bool {
	if q == "" {
		return true
	}
	q = strings.ToLower(q)
	return strings.Contains(strings.ToLower(r.name+" "+r.id+" "+r.tag+" "+r.block), q)
}

type (
	pollTickMsg   struct{ gen int }
	pollResultMsg struct {
		values  map[string]any
		errs    map[string]string
		abort   string
		elapsed time.Duration
		at      time.Time
	}
	writeDoneMsg struct {
		id, desc string
		err      error
		reread   bool
		v        any
		readErr  error
	}
	cmdDoneMsg struct {
		out     map[string]any
		err     error
		elapsed time.Duration
	}
	disconnectMsg struct{ reconnect bool }
	quitMsg       struct{}
)

type dashboard struct {
	dev     *client.Device
	mu      *sync.Mutex // serializes all Device use (its caches are not goroutine-safe)
	title   string
	summary string
	enums   enumIndex

	readable    []row
	writable    []row
	readableIDs map[string]bool
	cmds        []*moddefv1.Command

	values map[string]any
	errs   map[string]string
	hist   map[string][]float64

	tab           tab
	cursor        [numTabs]int
	offset        [numTabs]int
	width, height int

	filter    textinput.Model
	filtering bool

	paused, inFlight bool
	gen              int
	pollCancel       context.CancelFunc
	interval         time.Duration
	lastUpdate       time.Time
	lastCycle        time.Duration
	cycleErr         string

	note    string
	noteErr bool

	ov   overlay
	spin spinner.Model

	write writeState
	cmd   cmdState
}

func newDashboard(doc *moddefv1.ModDefDocument, dev *client.Device, title, summary string, interval time.Duration) *dashboard {
	d := &dashboard{
		dev: dev, mu: &sync.Mutex{}, title: title, summary: summary, enums: newEnumIndex(doc),
		readableIDs: map[string]bool{},
		values:      map[string]any{}, errs: map[string]string{}, hist: map[string][]float64{},
		interval: max(interval, minInterval), width: 100, height: 30,
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot)),
	}
	d.filter = textinput.New()
	d.filter.Prompt = "/"
	for _, pi := range dev.Points() {
		p := pi.Point
		r := row{
			id: p.GetPointId(), name: p.GetName(), unit: displayUnit(p.GetUnit()),
			block: pi.Block.GetName(), tag: measurandTag(p.GetMeasurand()), p: p, blk: pi.Block,
		}
		if r.name == "" {
			r.name = r.id
		}
		if r.block == "" {
			r.block = pi.Block.GetBlockId()
		}
		acc := p.GetAccess()
		// Same filters as the web dashboard: composed values aren't read
		// through the facade without an explicit window, and only readable
		// access modes are polled.
		if p.GetStorageType() != moddefv1.StorageType_COMPOSED &&
			(acc == moddefv1.AccessMode_READ_ONLY || acc == moddefv1.AccessMode_READ_WRITE) {
			d.readable = append(d.readable, r)
			d.readableIDs[r.id] = true
		}
		if acc == moddefv1.AccessMode_READ_WRITE || acc == moddefv1.AccessMode_WRITE_ONLY || acc == moddefv1.AccessMode_COMMAND {
			d.writable = append(d.writable, r)
		}
	}
	d.cmds = dev.Profile().GetCommands()
	return d
}

func (d *dashboard) init() tea.Cmd { return d.startPoll() }

func (d *dashboard) setSize(w, h int) {
	if w > 0 && h > 0 {
		d.width, d.height = w, h
	}
}

// stop cancels any in-flight poll or command.
func (d *dashboard) stop() {
	if d.pollCancel != nil {
		d.pollCancel()
	}
	if d.cmd.cancel != nil {
		d.cmd.cancel()
	}
}

func (d *dashboard) busy() bool { return d.ov == ovCmdRunning }

// startPoll begins one poll cycle now and invalidates any pending tick.
func (d *dashboard) startPoll() tea.Cmd {
	d.gen++
	if d.inFlight || d.paused || d.busy() || len(d.readable) == 0 {
		return nil
	}
	d.inFlight = true
	ctx, cancel := context.WithCancel(context.Background())
	d.pollCancel = cancel
	dev, mu, rows := d.dev, d.mu, d.readable
	return func() tea.Msg {
		start := time.Now()
		res := pollResultMsg{values: map[string]any{}, errs: map[string]string{}}
		mu.Lock()
		defer mu.Unlock()
		timeouts := 0
		for _, r := range rows {
			if ctx.Err() != nil {
				break
			}
			v, err := dev.ReadPoint(ctx, r.id)
			if err != nil {
				if ctx.Err() != nil {
					break
				}
				res.errs[r.id] = err.Error()
				if modbus.IsTimeout(err) {
					timeouts++
					if timeouts >= consecutiveTimeoutsAbort && len(res.values) == 0 {
						res.abort = "device not responding (" + err.Error() + ")"
						break
					}
				}
				continue
			}
			timeouts = 0
			res.values[r.id] = v
		}
		res.elapsed, res.at = time.Since(start), time.Now()
		return res
	}
}

// pausePoll cancels the in-flight cycle and any pending tick.
func (d *dashboard) pausePoll() {
	d.gen++
	if d.pollCancel != nil {
		d.pollCancel()
	}
}

func (d *dashboard) scheduleTick() tea.Cmd {
	if d.paused || d.busy() {
		return nil
	}
	gen := d.gen
	return tea.Tick(d.interval, func(time.Time) tea.Msg { return pollTickMsg{gen: gen} })
}

func (d *dashboard) applyPoll(res pollResultMsg) {
	for id, v := range res.values {
		d.values[id] = v
		delete(d.errs, id)
		if s, ok := numericSample(v); ok {
			d.hist[id] = pushSample(d.hist[id], s)
		}
	}
	for id, e := range res.errs {
		d.errs[id] = e
	}
	d.cycleErr = res.abort
	if len(res.values) > 0 {
		d.lastUpdate = res.at
	}
	d.lastCycle = res.elapsed
}

func (d *dashboard) setNote(s string, isErr bool) { d.note, d.noteErr = s, isErr }

func (d *dashboard) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case pollTickMsg:
		if msg.gen != d.gen {
			return nil
		}
		return d.startPoll()
	case pollResultMsg:
		d.inFlight, d.pollCancel = false, nil
		d.applyPoll(msg)
		return d.scheduleTick()
	case writeDoneMsg:
		return d.writeDone(msg)
	case cmdDoneMsg:
		return d.cmdDone(msg)
	case spinner.TickMsg:
		if d.busy() {
			var cmd tea.Cmd
			d.spin, cmd = d.spin.Update(msg)
			return cmd
		}
		return nil
	case tea.KeyMsg:
		return d.key(msg)
	}
	return nil
}

func (d *dashboard) key(k tea.KeyMsg) tea.Cmd {
	switch d.ov {
	case ovHelp, ovDetail:
		d.ov = ovNone
		return nil
	case ovWriteInput, ovWriteConfirm:
		return d.writeKey(k)
	case ovCmdForm, ovCmdConfirm, ovCmdRunning, ovCmdResult:
		return d.cmdKey(k)
	}

	if d.filtering {
		switch k.String() {
		case "esc":
			d.filtering = false
			d.filter.SetValue("")
			d.filter.Blur()
		case "enter":
			d.filtering = false
			d.filter.Blur()
		default:
			var cmd tea.Cmd
			d.filter, cmd = d.filter.Update(k)
			d.cursor[d.tab], d.offset[d.tab] = 0, 0
			return cmd
		}
		return nil
	}

	n := d.rowCount()
	page := max(d.bodyHeight()-2, 1)
	switch k.String() {
	case "q":
		return func() tea.Msg { return quitMsg{} }
	case "d":
		return func() tea.Msg { return disconnectMsg{} }
	case "r":
		return func() tea.Msg { return disconnectMsg{reconnect: true} }
	case "?":
		d.ov = ovHelp
	case "/":
		d.filtering = true
		return d.filter.Focus()
	case "esc":
		d.filter.SetValue("")
	case "tab", "right", "l":
		d.tab = (d.tab + 1) % numTabs
	case "shift+tab", "left", "h":
		d.tab = (d.tab + numTabs - 1) % numTabs
	case "1", "2", "3":
		d.tab = tab(k.String()[0] - '1')
	case "up", "k":
		d.cursor[d.tab] = max(d.cursor[d.tab]-1, 0)
	case "down", "j":
		d.cursor[d.tab] = min(d.cursor[d.tab]+1, max(n-1, 0))
	case "pgup":
		d.cursor[d.tab] = max(d.cursor[d.tab]-page, 0)
	case "pgdown", " ":
		d.cursor[d.tab] = min(d.cursor[d.tab]+page, max(n-1, 0))
	case "home", "g":
		d.cursor[d.tab] = 0
	case "end", "G":
		d.cursor[d.tab] = max(n-1, 0)
	case "p":
		d.paused = !d.paused
		if d.paused {
			d.pausePoll()
			d.setNote("polling paused", false)
			return nil
		}
		d.setNote("polling resumed", false)
		return d.startPoll()
	case "+", "=":
		return d.setInterval(d.interval * 2)
	case "-", "_":
		return d.setInterval(d.interval / 2)
	case "enter":
		return d.activate()
	}
	return nil
}

func (d *dashboard) setInterval(iv time.Duration) tea.Cmd {
	d.interval = min(max(iv, minInterval), time.Hour)
	d.setNote("poll every "+d.interval.String(), false)
	if d.inFlight || d.paused {
		return nil
	}
	d.gen++
	return d.scheduleTick()
}

// activate handles enter on the current tab's selected row.
func (d *dashboard) activate() tea.Cmd {
	switch d.tab {
	case tabValues:
		if _, ok := d.selectedRow(); ok {
			d.ov = ovDetail
		}
	case tabControls:
		if r, ok := d.selectedRow(); ok {
			return d.openWrite(r)
		}
	case tabCommands:
		if c, ok := d.selectedCommand(); ok {
			return d.openCommand(c)
		}
	}
	return nil
}

func (d *dashboard) visibleRows() []row {
	src := d.readable
	if d.tab == tabControls {
		src = d.writable
	}
	q := d.filter.Value()
	if q == "" {
		return src
	}
	var out []row
	for _, r := range src {
		if r.matches(q) {
			out = append(out, r)
		}
	}
	return out
}

func (d *dashboard) visibleCommands() []*moddefv1.Command {
	q := strings.ToLower(d.filter.Value())
	if q == "" {
		return d.cmds
	}
	var out []*moddefv1.Command
	for _, c := range d.cmds {
		if strings.Contains(strings.ToLower(c.GetName()+" "+c.GetCommandId()+" "+c.GetDescription()), q) {
			out = append(out, c)
		}
	}
	return out
}

func (d *dashboard) rowCount() int {
	if d.tab == tabCommands {
		return len(d.visibleCommands())
	}
	return len(d.visibleRows())
}

func (d *dashboard) selectedRow() (row, bool) {
	rows := d.visibleRows()
	i := d.cursor[d.tab]
	if i < 0 || i >= len(rows) {
		return row{}, false
	}
	return rows[i], true
}

func (d *dashboard) selectedCommand() (*moddefv1.Command, bool) {
	cs := d.visibleCommands()
	i := d.cursor[tabCommands]
	if i < 0 || i >= len(cs) {
		return nil, false
	}
	return cs[i], true
}

// bodyHeight is the number of lines between the tab bar and the status bar.
func (d *dashboard) bodyHeight() int { return max(d.height-6, 3) }

func (d *dashboard) view() string {
	var b strings.Builder
	b.WriteString(stTitle.Render("moddef") + stMuted.Render(" · ") + d.title + "\n")

	var tabs []string
	for i, name := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, name)
		switch tab(i) {
		case tabValues:
			label += fmt.Sprintf(" (%d)", len(d.readable))
		case tabControls:
			label += fmt.Sprintf(" (%d)", len(d.writable))
		case tabCommands:
			label += fmt.Sprintf(" (%d)", len(d.cmds))
		}
		if tab(i) == d.tab {
			tabs = append(tabs, stTabOn.Render(label))
		} else {
			tabs = append(tabs, stTabOff.Render(label))
		}
	}
	line := strings.Join(tabs, "   ")
	if d.filtering || d.filter.Value() != "" {
		line += "   " + d.filter.View()
	}
	b.WriteString(line + "\n")

	bh := d.bodyHeight()
	var body string
	switch d.ov {
	case ovHelp:
		body = modal(helpText(), d.width, bh)
	case ovDetail:
		r, _ := d.selectedRow()
		body = modal(d.detailView(r), d.width, bh)
	case ovWriteInput, ovWriteConfirm:
		body = modal(d.writeView(), d.width, bh)
	case ovCmdForm, ovCmdConfirm, ovCmdRunning, ovCmdResult:
		body = modal(d.cmdView(), d.width, bh)
	default:
		switch d.tab {
		case tabValues:
			body = d.valuesView(bh)
		case tabControls:
			body = d.controlsView(bh)
		case tabCommands:
			body = d.commandsView(bh)
		}
	}
	lines := strings.Split(body, "\n")
	for len(lines) < bh {
		lines = append(lines, "")
	}
	b.WriteString(strings.Join(lines[:bh], "\n") + "\n")
	b.WriteString(d.statusLine() + "\n")
	b.WriteString(d.noteLine() + "\n")
	b.WriteString(d.helpLine())
	return b.String()
}

func (d *dashboard) statusLine() string {
	var state string
	switch {
	case d.busy():
		state = stWarn.Render("◆ command")
	case d.paused:
		state = stWarn.Render("❚❚ paused")
	case d.cycleErr != "":
		state = stErr.Render("● no response")
	default:
		state = stOK.Render("● live")
	}
	parts := []string{state, d.summary, fmt.Sprintf("every %s", d.interval)}
	if !d.lastUpdate.IsZero() {
		parts = append(parts, "updated "+d.lastUpdate.Format("15:04:05"))
	}
	if d.lastCycle > 0 {
		parts = append(parts, "cycle "+d.lastCycle.Round(time.Millisecond).String())
	}
	if n := len(d.errs); n > 0 {
		parts = append(parts, stErr.Render(fmt.Sprintf("%d point error(s)", n)))
	}
	return lipgloss.NewStyle().MaxWidth(d.width).Render(strings.Join(parts, stMuted.Render(" · ")))
}

func (d *dashboard) noteLine() string {
	switch {
	case d.cycleErr != "":
		return stErr.Render("⚠ " + d.cycleErr)
	case d.note == "":
		return ""
	case d.noteErr:
		return stErr.Render("⚠ " + d.note)
	}
	return stOK.Render("✓ " + d.note)
}

func (d *dashboard) helpLine() string {
	switch d.ov {
	case ovHelp, ovDetail:
		return keyHelp("any key", "close")
	case ovWriteInput, ovCmdForm:
		return keyHelp("enter", "continue", "↑/↓", "move", "esc", "cancel")
	case ovWriteConfirm, ovCmdConfirm:
		return keyHelp("y", "confirm", "n/esc", "cancel")
	case ovCmdRunning:
		return keyHelp("esc", "abort command")
	case ovCmdResult:
		return keyHelp("any key", "close")
	}
	if d.filtering {
		return keyHelp("enter", "apply filter", "esc", "clear")
	}
	action := map[tab]string{tabValues: "details", tabControls: "write", tabCommands: "run"}[d.tab]
	return keyHelp("tab/1-3", "switch", "↑/↓", "move", "enter", action, "/", "filter", "p", "pause", "+/-", "interval", "?", "help", "q", "quit")
}

func helpText() string {
	return stTitle.Render("Keys") + "\n\n" + strings.Join([]string{
		"tab · ←/→ · 1 2 3   switch tab",
		"↑/↓ · j/k           move",
		"pgup/pgdn · g/G     page / top / bottom",
		"enter               details (Values), write (Controls), run (Commands)",
		"/                   filter rows; esc clears",
		"p                   pause / resume polling",
		"+ / -               slower / faster polling",
		"r                   reconnect",
		"d                   disconnect (back to connection form)",
		"q · ctrl+c          quit",
	}, "\n") + "\n\n" + stMuted.Render("Writes and commands always ask for confirmation.")
}
