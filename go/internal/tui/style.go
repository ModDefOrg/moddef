// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5A4FCF", Dark: "#9D8CFF"}
	colMuted  = lipgloss.AdaptiveColor{Light: "#6B6B6B", Dark: "#8A8A8A"}
	colOK     = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#4AC26B"}
	colErr    = lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#FF6B6B"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#E3B341"}
	colSel    = lipgloss.AdaptiveColor{Light: "#E8E4FF", Dark: "#2E2A4F"}

	stTitle    = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	stMuted    = lipgloss.NewStyle().Foreground(colMuted)
	stOK       = lipgloss.NewStyle().Foreground(colOK)
	stErr      = lipgloss.NewStyle().Foreground(colErr)
	stWarn     = lipgloss.NewStyle().Foreground(colWarn)
	stSel      = lipgloss.NewStyle().Background(colSel).Bold(true)
	stHeader   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	stTabOn    = lipgloss.NewStyle().Bold(true).Foreground(colAccent).Underline(true)
	stTabOff   = lipgloss.NewStyle().Foreground(colMuted)
	stSpark    = lipgloss.NewStyle().Foreground(colAccent)
	stLabel    = lipgloss.NewStyle().Foreground(colMuted).Width(12)
	stModalBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).Padding(0, 1)
)

// fit truncates s to w cells (with an ellipsis) and pads it to exactly w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) > w {
		s = runewidth.Truncate(s, w, "…")
	}
	return runewidth.FillRight(s, w)
}

// fitLeft is fit with right alignment (for numbers).
func fitLeft(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) > w {
		s = runewidth.Truncate(s, w, "…")
	}
	return runewidth.FillLeft(s, w)
}

// keyHelp renders "key action · key action" hints.
func keyHelp(pairs ...string) string {
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, lipgloss.NewStyle().Bold(true).Render(pairs[i])+" "+stMuted.Render(pairs[i+1]))
	}
	return strings.Join(parts, stMuted.Render(" · "))
}

// modal draws content in a bordered box centred in a w×h area.
func modal(content string, w, h int) string {
	// Wrap to the terminal instead of truncating (which would cut the
	// border): inner text width + 2 padding + 2 border must fit in w.
	inner := min(lipgloss.Width(content), max(w-4, 16))
	box := stModalBox.Width(inner + 2).Render(content)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}
