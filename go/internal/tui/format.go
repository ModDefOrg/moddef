// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ModDefOrg/moddef/go/codec"
	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// enumIndex maps enum type_id -> value -> name for label display and input.
type enumIndex map[string]*moddefv1.EnumType

func newEnumIndex(doc *moddefv1.ModDefDocument) enumIndex {
	idx := enumIndex{}
	for _, e := range doc.GetEnums() {
		idx[e.GetTypeId()] = e
	}
	return idx
}

// label returns the enum value name for raw, if the type and value are known.
func (idx enumIndex) label(typeID string, raw int64) (string, bool) {
	for _, v := range idx[typeID].GetValues() {
		if v.GetValue() == raw {
			return v.GetName(), true
		}
	}
	return "", false
}

// formatValue renders a decoded value (see codec.DecodePoint for the kinds)
// for display. vt/precision come from the point (or command result) that
// produced it; either may be zero.
func formatValue(v any, vt *moddefv1.ValueType, precision uint32, enums enumIndex) string {
	if et := vt.GetEnumRef(); et != nil {
		if raw, ok := asInt64(v); ok {
			if name, ok := enums.label(et.GetTypeId(), raw); ok {
				return name
			}
			return strconv.FormatInt(raw, 10)
		}
	}
	switch x := v.(type) {
	case nil:
		return "—"
	case codec.Unavailable:
		return "n/a"
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return formatFloat(x, precision)
	case *big.Rat:
		if precision > 0 {
			return x.FloatString(int(precision))
		}
		if x.IsInt() {
			return x.Num().String()
		}
		return trimZeros(x.FloatString(3))
	case string:
		return x
	case []byte:
		return hexBytes(x)
	case []string:
		if len(x) == 0 {
			return "none"
		}
		return strings.Join(x, ", ")
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+formatValue(x[k], nil, 0, enums))
		}
		return strings.Join(parts, " ")
	default:
		return fmt.Sprint(v)
	}
}

func formatFloat(f float64, precision uint32) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return strconv.FormatFloat(f, 'g', -1, 64)
	}
	if precision > 0 {
		return strconv.FormatFloat(f, 'f', int(precision), 64)
	}
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatFloat(f, 'f', 0, 64)
	}
	return trimZeros(strconv.FormatFloat(math.Round(f*1000)/1000, 'f', 3, 64))
}

func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func hexBytes(b []byte) string {
	h := hex.EncodeToString(b)
	var sb strings.Builder
	for i := 0; i < len(h); i += 2 {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(h[i : i+2])
	}
	return sb.String()
}

// numericSample is the value as a plottable number, or false for kinds a
// sparkline can't show. Booleans plot as 0/1 (a square wave), like the web
// dashboard.
func numericSample(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case *big.Rat:
		f, _ := x.Float64()
		return f, true
	}
	return 0, false
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case uint64:
		return int64(x), true
	case *big.Rat:
		if x.IsInt() {
			return x.Num().Int64(), true
		}
	}
	return 0, false
}

// measurandTag is a compact rendering of a point's semantic tuple, e.g.
// "active_power import L1".
func measurandTag(m *moddefv1.MeasurandRef) string {
	if m == nil || m.GetBaseQuantity() == "" {
		return ""
	}
	parts := []string{m.GetBaseQuantity()}
	// Unspecified, NONE and instantaneous qualifiers carry no information
	// worth a column.
	add := func(s string) {
		if strings.Contains(s, "UNSPECIFIED") || strings.Contains(s, "NONE") || strings.Contains(s, "INSTANTANEOUS") {
			return
		}
		parts = append(parts, strings.ToLower(s))
	}
	add(m.GetDirection().String())
	if p := m.GetPhaseRef().String(); !strings.Contains(p, "UNSPECIFIED") && !strings.Contains(p, "NONE") {
		parts = append(parts, strings.ReplaceAll(p, "_", "-"))
	}
	add(m.GetAggregation().String())
	add(m.GetLocation().String())
	add(m.GetAccumulation().String())
	return strings.Join(parts, " ")
}

// constraintHint summarises §11.4 write constraints, e.g. "6–32 A, step 1".
func constraintHint(p *moddefv1.Point, enums enumIndex) string {
	c := p.GetWrite().GetConstraints()
	var parts []string
	if allowed := c.GetAllowedValues(); len(allowed) > 0 {
		vals := make([]string, 0, len(allowed))
		for _, a := range allowed {
			vals = append(vals, formatValue(a, p.GetValueType(), 0, enums))
		}
		parts = append(parts, "one of "+strings.Join(vals, ", "))
	}
	rat := func(r *moddefv1.Rational) (string, bool) {
		if r.GetDenominator() == 0 {
			return "", false
		}
		return trimZeros(big.NewRat(r.GetNumerator(), r.GetDenominator()).FloatString(6)), true
	}
	lo, hasLo := rat(c.GetMinValue())
	hi, hasHi := rat(c.GetMaxValue())
	switch {
	case hasLo && hasHi:
		parts = append(parts, lo+"…"+hi)
	case hasLo:
		parts = append(parts, "≥ "+lo)
	case hasHi:
		parts = append(parts, "≤ "+hi)
	}
	if s, ok := rat(c.GetStep()); ok && c.GetStep().GetNumerator() != 0 {
		parts = append(parts, "step "+s)
	}
	hint := strings.Join(parts, ", ")
	if u := displayUnit(p.GetUnit()); u != "" {
		if hint == "" {
			return u
		}
		hint += " " + u
	}
	return hint
}

// displayUnit hides the dimensionless unit "1" (power factor, ratios).
func displayUnit(u string) string {
	if u == "1" {
		return ""
	}
	return u
}
