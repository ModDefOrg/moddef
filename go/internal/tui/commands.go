// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

type paramInput struct {
	p       *moddefv1.CommandParam
	input   textinput.Model
	choices []choice
	choice  int
}

type cmdState struct {
	c       *moddefv1.Command
	inputs  []paramInput
	focus   int
	params  map[string]any
	shown   map[string]string // params as confirmed, for display
	err     string
	cancel  context.CancelFunc
	started time.Time
	out     map[string]any
	runErr  error
	elapsed time.Duration
}

func commandName(c *moddefv1.Command) string {
	if n := c.GetName(); n != "" {
		return n
	}
	return c.GetCommandId()
}

func (d *dashboard) openCommand(c *moddefv1.Command) tea.Cmd {
	s := cmdState{c: c}
	for _, p := range c.GetParams() {
		pi := paramInput{p: p, choices: choicesFor(p.GetValueType(), nil, d.enums)}
		if pi.choices != nil && !p.GetRequired() {
			pi.choices = append([]choice{{label: "— omit"}}, pi.choices...)
		}
		if pi.choices == nil {
			pi.input = textinput.New()
			pi.input.Prompt = ""
			pi.input.Placeholder = typeHint(p.GetValueType(), p.GetStorageType())
			if !p.GetRequired() {
				pi.input.Placeholder += " (optional)"
			}
			pi.input.CharLimit = 1024
			pi.input.Width = 36
		}
		s.inputs = append(s.inputs, pi)
	}
	d.cmd = s
	if len(s.inputs) == 0 {
		d.cmd.params, d.cmd.shown = map[string]any{}, map[string]string{}
		d.ov = ovCmdConfirm
		return nil
	}
	d.ov = ovCmdForm
	return d.focusParam()
}

func (d *dashboard) focusParam() tea.Cmd {
	var cmd tea.Cmd
	for i := range d.cmd.inputs {
		in := &d.cmd.inputs[i]
		if in.choices != nil {
			continue
		}
		if i == d.cmd.focus {
			cmd = in.input.Focus()
		} else {
			in.input.Blur()
		}
	}
	return cmd
}

// collectParams validates the form into RunCommand's params map.
func (d *dashboard) collectParams() (map[string]any, map[string]string, error) {
	params, shown := map[string]any{}, map[string]string{}
	for _, in := range d.cmd.inputs {
		field := in.p.GetField()
		var v any
		if in.choices != nil {
			c := in.choices[in.choice]
			if c.value == nil {
				continue
			}
			v = c.value
			shown[field] = c.label
		} else {
			text := in.input.Value()
			if strings.TrimSpace(text) == "" {
				if in.p.GetRequired() {
					return nil, nil, fmt.Errorf("%s is required", field)
				}
				continue
			}
			var err error
			if v, err = parseValue(in.p.GetValueType(), in.p.GetStorageType(), text, d.enums); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", field, err)
			}
			shown[field] = formatValue(v, in.p.GetValueType(), 0, d.enums)
		}
		params[field] = v
	}
	return params, shown, nil
}

func (d *dashboard) cmdKey(k tea.KeyMsg) tea.Cmd {
	s := &d.cmd
	switch d.ov {
	case ovCmdResult:
		d.ov = ovNone
		return nil
	case ovCmdRunning:
		if k.String() == "esc" && s.cancel != nil {
			s.cancel()
			d.setNote("aborting "+commandName(s.c)+"…", true)
		}
		return nil
	case ovCmdConfirm:
		switch k.String() {
		case "y", "Y":
			return d.runCommand()
		case "n", "N", "esc":
			if len(s.inputs) == 0 {
				d.ov = ovNone
				return nil
			}
			d.ov = ovCmdForm
			return d.focusParam()
		}
		return nil
	}

	// ovCmdForm
	in := &s.inputs[s.focus]
	switch k.String() {
	case "esc":
		d.ov = ovNone
		return nil
	case "up", "shift+tab":
		s.focus = cycle(s.focus, len(s.inputs), -1)
		return d.focusParam()
	case "down", "tab":
		s.focus = cycle(s.focus, len(s.inputs), 1)
		return d.focusParam()
	case "left", "right":
		if in.choices != nil {
			dir := 1
			if k.String() == "left" {
				dir = -1
			}
			in.choice = cycle(in.choice, len(in.choices), dir)
			return nil
		}
	case "enter":
		params, shown, err := d.collectParams()
		if err != nil {
			s.err = err.Error()
			return nil
		}
		s.err, s.params, s.shown = "", params, shown
		d.ov = ovCmdConfirm
		return nil
	}
	if in.choices == nil {
		var cmd tea.Cmd
		in.input, cmd = in.input.Update(k)
		return cmd
	}
	return nil
}

func (d *dashboard) runCommand() tea.Cmd {
	d.pausePoll() // free the bus; polling resumes when the command ends
	ctx, cancel := context.WithCancel(context.Background())
	s := &d.cmd
	s.cancel, s.started, s.out, s.runErr = cancel, time.Now(), nil, nil
	d.ov = ovCmdRunning
	dev, mu, id, params := d.dev, d.mu, s.c.GetCommandId(), s.params
	run := func() tea.Msg {
		defer cancel()
		start := time.Now()
		mu.Lock()
		defer mu.Unlock()
		out, err := dev.RunCommand(ctx, id, params)
		return cmdDoneMsg{out: out, err: err, elapsed: time.Since(start)}
	}
	return tea.Batch(run, d.spin.Tick)
}

func (d *dashboard) cmdDone(msg cmdDoneMsg) tea.Cmd {
	s := &d.cmd
	s.out, s.runErr, s.elapsed, s.cancel = msg.out, msg.err, msg.elapsed, nil
	d.ov = ovCmdResult
	if msg.err != nil {
		d.setNote(commandName(s.c)+" failed: "+msg.err.Error(), true)
	} else {
		d.setNote(fmt.Sprintf("%s finished in %s", commandName(s.c), msg.elapsed.Round(time.Millisecond)), false)
	}
	return d.startPoll()
}

func (d *dashboard) cmdView() string {
	s := d.cmd
	c := s.c
	var b strings.Builder
	b.WriteString(stTitle.Render(commandName(c)) + stMuted.Render("  "+c.GetCommandId()) + "\n")
	if desc := c.GetDescription(); desc != "" {
		b.WriteString(stMuted.Render(desc) + "\n")
	}
	b.WriteString("\n")

	switch d.ov {
	case ovCmdForm:
		for i, in := range s.inputs {
			marker := "  "
			if i == s.focus {
				marker = stTitle.Render("▸ ")
			}
			label := in.p.GetField()
			if in.p.GetRequired() {
				label += "*"
			}
			var val string
			if in.choices != nil {
				val = in.choices[in.choice].label
				if i == s.focus {
					val = stSel.Render("‹ " + val + " ›")
				}
			} else {
				val = in.input.View()
			}
			b.WriteString(marker + fit(label, 18) + " " + val + "\n")
		}
		b.WriteString(stMuted.Render("\n* required"))
		if s.err != "" {
			b.WriteString("\n" + stErr.Render("⚠ "+s.err))
		}
	case ovCmdConfirm:
		if len(s.shown) == 0 {
			b.WriteString(stMuted.Render("No parameters.") + "\n")
		}
		for _, in := range s.inputs {
			if v, ok := s.shown[in.p.GetField()]; ok {
				b.WriteString(kv(in.p.GetField(), v))
			}
		}
		b.WriteString(fmt.Sprintf("\n%d step(s) will run against the device.\n", len(c.GetSteps())))
		b.WriteString(stWarn.Render(fmt.Sprintf("Run %q?", commandName(c))) + "  (y/N)")
	case ovCmdRunning:
		b.WriteString(fmt.Sprintf("%s running… %s\n\n", d.spin.View(), time.Since(s.started).Round(100*time.Millisecond)))
		for _, st := range c.GetSteps() {
			b.WriteString(stMuted.Render("  · "+stepSummary(st)) + "\n")
		}
	case ovCmdResult:
		if s.runErr != nil {
			b.WriteString(stErr.Render("✗ failed after "+s.elapsed.Round(time.Millisecond).String()) + "\n\n")
			b.WriteString(s.runErr.Error())
			break
		}
		b.WriteString(stOK.Render("✓ finished in "+s.elapsed.Round(time.Millisecond).String()) + "\n\n")
		if len(c.GetResults()) == 0 {
			b.WriteString(stMuted.Render("No results declared."))
		}
		for _, r := range c.GetResults() {
			vt := r.GetValueType()
			if r.GetEnumRef() != nil {
				vt = &moddefv1.ValueType{Kind: &moddefv1.ValueType_EnumRef{EnumRef: r.GetEnumRef()}}
			}
			b.WriteString(kv(r.GetField(), formatValue(s.out[r.GetField()], vt, 0, d.enums)))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func stepSummary(st *moddefv1.CommandStep) string {
	name := st.GetName()
	switch {
	case st.GetWrite() != nil:
		w := st.GetWrite()
		if w.GetParam() != "" {
			return fmt.Sprintf("%s: write param %s", name, w.GetParam())
		}
		return fmt.Sprintf("%s: write %d to %s", name, w.GetTrigger().GetValue(), w.GetTrigger().GetPointId())
	case st.GetPoll() != nil:
		p := st.GetPoll()
		return fmt.Sprintf("%s: poll %s until %s", name, p.GetPointId(), strings.ToLower(p.GetUntil().GetOp().String()))
	case st.GetRead() != nil:
		return fmt.Sprintf("%s: read %s", name, st.GetRead().GetPointId())
	}
	return name
}
