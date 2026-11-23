// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// choice is one selectable value for enum, bool and allowed_values inputs.
type choice struct {
	label string
	value any // nil = omit (optional command params)
}

// choicesFor returns the closed set of values an input may take, or nil
// when free text is expected.
func choicesFor(vt *moddefv1.ValueType, allowed []int64, enums enumIndex) []choice {
	var out []choice
	if len(allowed) > 0 {
		for _, a := range allowed {
			label := formatValue(a, vt, 0, enums)
			if label != fmt.Sprint(a) {
				label += fmt.Sprintf(" (%d)", a)
			}
			out = append(out, choice{label: label, value: a})
		}
		return out
	}
	if et := vt.GetEnumRef(); et != nil {
		for _, v := range enums[et.GetTypeId()].GetValues() {
			out = append(out, choice{label: fmt.Sprintf("%s (%d)", v.GetName(), v.GetValue()), value: v.GetValue()})
		}
		return out
	}
	if vt.GetPrimitive() == moddefv1.PrimitiveType_BOOL {
		return []choice{{"false", false}, {"true", true}}
	}
	return nil
}

// typeHint names the expected input kind, e.g. "decimal", "enum mode".
func typeHint(vt *moddefv1.ValueType, st moddefv1.StorageType) string {
	switch {
	case vt.GetEnumRef() != nil:
		return "enum " + vt.GetEnumRef().GetTypeId()
	case vt.GetFlags() != nil:
		return "flags, comma-separated"
	case st == moddefv1.StorageType_BYTES_RAW || vt.GetPrimitive() == moddefv1.PrimitiveType_BYTES:
		return "hex bytes"
	case vt.GetPrimitive() == moddefv1.PrimitiveType_DATETIME:
		return "RFC 3339 time"
	case vt.GetPrimitive() != moddefv1.PrimitiveType_PRIMITIVE_TYPE_UNSPECIFIED:
		return strings.ToLower(vt.GetPrimitive().String())
	}
	return strings.ToLower(st.String())
}

type writeState struct {
	r       row
	input   textinput.Model
	choices []choice
	choice  int
	value   any
	text    string
	err     string
}

func (d *dashboard) openWrite(r row) tea.Cmd {
	p := r.p
	w := writeState{r: r, choices: choicesFor(p.GetValueType(), p.GetWrite().GetConstraints().GetAllowedValues(), d.enums)}
	cur, known := d.values[r.id]
	if len(w.choices) > 0 {
		if known {
			for i, c := range w.choices {
				if fmt.Sprint(c.value) == fmt.Sprint(cur) {
					w.choice = i
				}
			}
		}
	} else {
		w.input = textinput.New()
		w.input.Prompt = "› "
		w.input.Placeholder = typeHint(p.GetValueType(), p.GetStorageType())
		w.input.CharLimit = 512
		w.input.Width = 40
		if known && d.errs[r.id] == "" {
			w.input.SetValue(formatValue(cur, p.GetValueType(), 0, d.enums))
		}
	}
	d.write = w
	d.ov = ovWriteInput
	if w.choices == nil {
		return d.write.input.Focus()
	}
	return nil
}

func (d *dashboard) writeKey(k tea.KeyMsg) tea.Cmd {
	w := &d.write
	p := w.r.p
	if d.ov == ovWriteConfirm {
		switch k.String() {
		case "y", "Y":
			d.ov = ovNone
			return d.doWrite()
		case "n", "N":
			d.ov = ovWriteInput
		case "esc":
			d.ov = ovNone
		}
		return nil
	}
	switch k.String() {
	case "esc":
		d.ov = ovNone
		return nil
	case "up", "shift+tab":
		if w.choices != nil {
			w.choice = cycle(w.choice, len(w.choices), -1)
			return nil
		}
	case "down", "tab":
		if w.choices != nil {
			w.choice = cycle(w.choice, len(w.choices), 1)
			return nil
		}
	case "enter":
		if w.choices != nil {
			c := w.choices[w.choice]
			w.value, w.text = c.value, c.label
		} else {
			v, err := parseValue(p.GetValueType(), p.GetStorageType(), w.input.Value(), d.enums)
			if err != nil {
				w.err = err.Error()
				return nil
			}
			w.value, w.text = v, formatValue(v, p.GetValueType(), 0, d.enums)
		}
		if u := displayUnit(p.GetUnit()); u != "" {
			w.text += " " + u
		}
		w.err = ""
		d.ov = ovWriteConfirm
		return nil
	}
	if w.choices == nil {
		var cmd tea.Cmd
		w.input, cmd = w.input.Update(k)
		return cmd
	}
	return nil
}

func (d *dashboard) doWrite() tea.Cmd {
	// Free the bus: the in-flight poll cycle stops at its next point and the
	// loop resumes on its own after the write.
	if d.pollCancel != nil {
		d.pollCancel()
	}
	w := d.write
	dev, mu := d.dev, d.mu
	id, v, reread := w.r.id, w.value, d.readableIDs[w.r.id]
	desc := fmt.Sprintf("%s = %s", w.r.name, w.text)
	d.setNote("writing "+desc+"…", false)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
		defer cancel()
		mu.Lock()
		defer mu.Unlock()
		msg := writeDoneMsg{id: id, desc: desc, reread: reread}
		if msg.err = dev.WritePoint(ctx, id, v); msg.err == nil && reread {
			msg.v, msg.readErr = dev.ReadPoint(ctx, id)
		}
		return msg
	}
}

func (d *dashboard) writeDone(msg writeDoneMsg) tea.Cmd {
	if msg.err != nil {
		d.setNote("write "+msg.desc+" failed: "+msg.err.Error(), true)
		return nil
	}
	d.setNote("wrote "+msg.desc, false)
	if msg.reread {
		if msg.readErr != nil {
			d.errs[msg.id] = msg.readErr.Error()
		} else {
			d.values[msg.id] = msg.v
			delete(d.errs, msg.id)
			if s, ok := numericSample(msg.v); ok {
				d.hist[msg.id] = pushSample(d.hist[msg.id], s)
			}
		}
	}
	return nil
}

func (d *dashboard) writeView() string {
	w := d.write
	p := w.r.p
	var b strings.Builder
	b.WriteString(stTitle.Render("Write "+w.r.name) + stMuted.Render("  "+w.r.id) + "\n")
	if desc := p.GetDescription(); desc != "" {
		b.WriteString(stMuted.Render(desc) + "\n")
	}
	b.WriteString("\n")
	if d.readableIDs[w.r.id] {
		cur, _ := d.valueCell(w.r)
		b.WriteString(kv("Current", strings.TrimSpace(cur+" "+w.r.unit)))
	}
	if h := constraintHint(p, d.enums); h != "" {
		b.WriteString(kv("Allowed", h))
	}
	if beh := p.GetWrite().GetBehavior(); beh != moddefv1.WriteBehavior(0) {
		b.WriteString(kv("Behaviour", beh.String()))
	}
	b.WriteString("\n")

	if d.ov == ovWriteConfirm {
		b.WriteString(stWarn.Render(fmt.Sprintf("Write %s to %q?", w.text, w.r.name)) + "  (y/N)")
		return b.String()
	}
	if w.choices != nil {
		for i, c := range w.choices {
			if i == w.choice {
				b.WriteString(stSel.Render("▸ "+c.label) + "\n")
			} else {
				b.WriteString("  " + c.label + "\n")
			}
		}
	} else {
		b.WriteString(w.input.View() + "\n")
	}
	if w.err != "" {
		b.WriteString("\n" + stErr.Render("⚠ "+w.err))
	}
	return strings.TrimRight(b.String(), "\n")
}
