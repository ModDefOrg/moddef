// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// listLine is one rendered body line. The selected line is drawn from its
// plain text with the selection style (inner styling would cancel the
// highlight); header lines stay visible above the first row of their block.
type listLine struct {
	styled, plain string
	sel, header   bool
}

// cells joins (text, style) pairs into a styled and a plain line.
func cells(parts ...any) listLine {
	var st, pl strings.Builder
	for i := 0; i+1 < len(parts); i += 2 {
		text := parts[i].(string)
		pl.WriteString(text)
		if style, ok := parts[i+1].(*lipgloss.Style); ok && style != nil {
			st.WriteString(style.Render(text))
		} else {
			st.WriteString(text)
		}
	}
	return listLine{styled: st.String(), plain: pl.String()}
}

// scroll windows lines to h rows keeping the selected line visible, updating
// the tab's stored offset.
func (d *dashboard) scroll(lines []listLine, h int) string {
	t := d.tab
	sel := -1
	for i, l := range lines {
		if l.sel {
			sel = i
			break
		}
	}
	if sel >= 0 {
		if sel < d.offset[t] {
			d.offset[t] = sel
			if sel > 0 && lines[sel-1].header {
				d.offset[t] = sel - 1
			}
		}
		if sel >= d.offset[t]+h {
			d.offset[t] = sel - h + 1
		}
	}
	d.offset[t] = max(min(d.offset[t], len(lines)-h), 0)
	end := min(d.offset[t]+h, len(lines))
	out := make([]string, 0, h)
	for _, l := range lines[d.offset[t]:end] {
		if l.sel {
			out = append(out, stSel.Render(fit("▸"+strings.TrimPrefix(l.plain, " "), d.width)))
			continue
		}
		out = append(out, l.styled)
	}
	return strings.Join(out, "\n")
}

// columns splits the terminal width into name/value/unit/spark/tag widths.
func (d *dashboard) columns() (name, val, unit, spark, tag int) {
	w := d.width - 2 // cursor marker
	val, unit = 16, 7
	spark = 0
	if w >= 90 {
		spark = 20
	}
	name = min(max(w/3, 16), 40)
	tag = max(w-name-val-unit-spark-4, 0)
	return
}

func (d *dashboard) valueCell(r row) (string, bool) {
	if e, ok := d.errs[r.id]; ok && e != "" {
		return "err", true
	}
	v, ok := d.values[r.id]
	if !ok {
		return "—", false
	}
	return formatValue(v, r.p.GetValueType(), r.p.GetDisplayPrecision(), d.enums), false
}

func (d *dashboard) valuesView(h int) string {
	rows := d.visibleRows()
	if len(rows) == 0 {
		if len(d.readable) == 0 {
			return stMuted.Render("  This profile has no readable points.")
		}
		return stMuted.Render("  No points match the filter.")
	}
	d.cursor[tabValues] = min(d.cursor[tabValues], len(rows)-1)
	nw, vw, uw, sw, tw := d.columns()
	var lines []listLine
	prevBlock := ""
	for i, r := range rows {
		if r.block != prevBlock {
			hdr := cells(r.block, &stHeader, " "+r.blk.GetSpace().String(), &stMuted)
			hdr.header = true
			lines = append(lines, hdr)
			prevBlock = r.block
		}
		val, isErr := d.valueCell(r)
		var vst *lipgloss.Style
		if isErr {
			vst = &stErr
		}
		parts := []any{"  " + fit(r.name, nw) + " ", nil, fitLeft(val, vw), vst, " " + fit(r.unit, uw), nil}
		if sw > 0 {
			parts = append(parts, " ", nil, fit(sparkline(d.hist[r.id], sw), sw), &stSpark)
		}
		if tw > 0 {
			parts = append(parts, " ", nil, fit(r.tag, tw), &stMuted)
		}
		l := cells(parts...)
		l.sel = i == d.cursor[tabValues]
		lines = append(lines, l)
	}
	return d.scroll(lines, h)
}

func (d *dashboard) controlsView(h int) string {
	rows := d.visibleRows()
	if len(rows) == 0 {
		if len(d.writable) == 0 {
			return stMuted.Render("  This profile has no writable points.")
		}
		return stMuted.Render("  No points match the filter.")
	}
	d.cursor[tabControls] = min(d.cursor[tabControls], len(rows)-1)
	nw, vw, uw, _, _ := d.columns()
	hw := max(d.width-nw-vw-uw-14, 0)
	var lines []listLine
	for i, r := range rows {
		val := "write-only"
		if d.readableIDs[r.id] {
			val, _ = d.valueCell(r)
		}
		acc := strings.ToLower(strings.ReplaceAll(r.p.GetAccess().String(), "_", "-"))
		l := cells("  "+fit(r.name, nw)+" "+fitLeft(val, vw)+" "+fit(r.unit, uw)+" ", nil,
			fit(acc, 10)+" "+fit(constraintHint(r.p, d.enums), hw), &stMuted)
		l.sel = i == d.cursor[tabControls]
		lines = append(lines, l)
	}
	return d.scroll(lines, h)
}

func (d *dashboard) commandsView(h int) string {
	cs := d.visibleCommands()
	if len(cs) == 0 {
		if len(d.cmds) == 0 {
			return stMuted.Render("  This profile defines no commands (§11.7).")
		}
		return stMuted.Render("  No commands match the filter.")
	}
	d.cursor[tabCommands] = min(d.cursor[tabCommands], len(cs)-1)
	nw := min(max(d.width/4, 16), 32)
	iw := min(max(d.width/5, 12), 28)
	dw := max(d.width-nw-iw-16, 0)
	var lines []listLine
	for i, c := range cs {
		name := c.GetName()
		if name == "" {
			name = c.GetCommandId()
		}
		params := fmt.Sprintf("%d param(s)", len(c.GetParams()))
		l := cells("  "+fit(name, nw)+" ", nil, fit(c.GetCommandId(), iw), &stMuted,
			" "+fit(params, 11)+" ", nil, fit(c.GetDescription(), dw), &stMuted)
		l.sel = i == d.cursor[tabCommands]
		lines = append(lines, l)
	}
	return d.scroll(lines, h)
}

func kv(label, value string) string {
	if value == "" {
		return ""
	}
	return stMuted.Render(fit(label, max(12, runewidth.StringWidth(label)+2))) + value + "\n"
}

func (d *dashboard) detailView(r row) string {
	if r.p == nil {
		return ""
	}
	p, m := r.p, r.p.GetMapping()
	var b strings.Builder
	b.WriteString(stTitle.Render(r.name) + stMuted.Render("  "+r.id) + "\n")
	if desc := p.GetDescription(); desc != "" {
		b.WriteString(desc + "\n")
	}
	b.WriteString("\n")
	val, _ := d.valueCell(r)
	if v, ok := d.values[r.id]; ok {
		val = formatValue(v, p.GetValueType(), p.GetDisplayPrecision(), d.enums)
		if r.unit != "" {
			val += " " + r.unit
		}
	}
	b.WriteString(kv("Value", val))
	if e := d.errs[r.id]; e != "" {
		b.WriteString(kv("Error", stErr.Render(e)))
	}
	b.WriteString(kv("Measurand", r.tag))
	b.WriteString(kv("Block", fmt.Sprintf("%s (%s)", r.block, r.blk.GetBlockId())))
	space := m.GetSpace()
	if space == moddefv1.AddressSpace_ADDRESS_SPACE_UNSPECIFIED {
		space = r.blk.GetSpace()
	}
	addr := fmt.Sprintf("%s offset %d", space, m.GetOffset())
	if r.blk.GetDiscovery() != nil {
		addr = fmt.Sprintf("%s model %d +%d", space, r.blk.GetDiscovery().GetModelId(), m.GetModelRelativeOffset())
	}
	if n := m.GetLengthWords(); n > 0 {
		addr += fmt.Sprintf(" · %d word(s)", n)
	}
	b.WriteString(kv("Address", addr))
	b.WriteString(kv("Storage", fmt.Sprintf("%s · %s / %s", p.GetStorageType(), m.GetByteOrder(), m.GetWordOrder())))
	b.WriteString(kv("Access", p.GetAccess().String()))
	if t := p.GetTransform(); t.GetScale() != nil {
		b.WriteString(kv("Scale", fmt.Sprintf("%d/%d", t.GetScale().GetNumerator(), t.GetScale().GetDenominator())))
	} else if sr := t.GetScaleRef(); sr != nil {
		b.WriteString(kv("Scale", fmt.Sprintf("%s via %s", sr.GetMode(), sr.GetPointId())))
	}
	if ms := p.GetRecommendedPollPeriodMs(); ms > 0 {
		b.WriteString(kv("Poll hint", fmt.Sprintf("%d ms", ms)))
	}
	return strings.TrimRight(b.String(), "\n")
}
