// SPDX-License-Identifier: Apache-2.0

package tui

import "strings"

// historyLen is how many polls of history each row keeps.
const historyLen = 60

var sparkRunes = []rune("▁▂▃▄▅▆▇█")

// sparkline renders the last width samples as block characters. It returns
// "" until the value has actually moved, so a trend only appears on rows that
// are changing (the web dashboard's rule) instead of decorating every static
// setpoint.
func sparkline(samples []float64, width int) string {
	if width <= 0 || len(samples) < 2 {
		return ""
	}
	if len(samples) > width {
		samples = samples[len(samples)-width:]
	}
	lo, hi := samples[0], samples[0]
	for _, s := range samples {
		lo, hi = min(lo, s), max(hi, s)
	}
	if lo == hi {
		return ""
	}
	var sb strings.Builder
	top := float64(len(sparkRunes) - 1)
	for _, s := range samples {
		sb.WriteRune(sparkRunes[int((s-lo)/(hi-lo)*top+0.5)])
	}
	return sb.String()
}

// pushSample appends s, keeping at most historyLen samples.
func pushSample(h []float64, s float64) []float64 {
	if len(h) >= historyLen {
		h = append(h[:0:0], h[len(h)-historyLen+1:]...)
	}
	return append(h, s)
}
