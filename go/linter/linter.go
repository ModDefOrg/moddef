// Package linter validates a ModDef document against the rule registry
// (spec/clarifications.md §7). It implements the rules exercised by the
// compliance fixtures; more rules are added alongside the registry.
package linter

import (
	"fmt"
	"strings"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// Severity of a finding.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

// Finding is a single rule violation.
type Finding struct {
	Rule     string
	Severity Severity
	Message  string
	Path     string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s [%s] %s: %s", f.Rule, f.Severity, f.Path, f.Message)
}

// Result is the outcome of linting a document.
type Result struct {
	Findings []Finding
}

// HasErrors reports whether any finding is an error.
func (r Result) HasErrors() bool {
	for _, f := range r.Findings {
		if f.Severity == Error {
			return true
		}
	}
	return false
}

// knownBaseQuantities are the catalog base quantities (spec §22.1 / §23).
var knownBaseQuantities = set(
	"active_power", "reactive_power", "apparent_power", "power_factor",
	"energy_active", "energy_reactive", "energy_apparent",
	"voltage", "current", "frequency", "temperature",
	"state_of_charge", "state_of_health",
	"battery_voltage", "battery_current", "battery_power",
	"charge_limit", "discharge_limit",
	"pv_voltage", "pv_current", "pv_power", "dc_bus_voltage",
	"inverter_temperature", "inverter_status",
	"device_status", "alarm_status", "fault_code", "warning_code",
	"communication_status",
)

// unitsByBase lists units considered compatible with each base quantity.
var unitsByBase = map[string][]string{
	"voltage":        {"V", "kV", "mV"},
	"battery_voltage": {"V", "kV", "mV"},
	"pv_voltage":     {"V", "kV", "mV"},
	"dc_bus_voltage": {"V", "kV", "mV"},
	"current":        {"A", "mA", "kA"},
	"battery_current": {"A", "mA", "kA"},
	"pv_current":     {"A", "mA", "kA"},
	"active_power":   {"W", "kW", "MW"},
	"battery_power":  {"W", "kW", "MW"},
	"pv_power":       {"W", "kW", "MW"},
	"reactive_power": {"var", "kvar", "Mvar"},
	"apparent_power": {"VA", "kVA", "MVA"},
	"energy_active":  {"Wh", "kWh", "MWh"},
	"energy_reactive": {"varh", "kvarh"},
	"energy_apparent": {"VAh", "kVAh"},
	"frequency":      {"Hz"},
	"temperature":    {"degC", "K"},
	"inverter_temperature": {"degC", "K"},
	"state_of_charge": {"%"},
	"state_of_health": {"%"},
	"power_factor":   {"1", ""},
}

// knownUnits is the set of recognized unit strings (spec §10.3).
var knownUnits = set(
	"V", "kV", "mV", "A", "mA", "kA", "W", "kW", "MW", "var", "kvar", "Mvar",
	"VA", "kVA", "MVA", "Wh", "kWh", "MWh", "varh", "kvarh", "VAh", "kVAh",
	"Hz", "%", "degC", "K", "Ohm", "uF", "1", "s", "ms", "min", "h",
)

// Lint runs all implemented rules over a document.
func Lint(doc *moddefv1.ModDefDocument) Result {
	var r Result
	add := func(rule string, sev Severity, path, msg string) {
		r.Findings = append(r.Findings, Finding{rule, sev, msg, path})
	}

	// §28.1 Structural
	if doc.GetDocId() == "" {
		add("MDE001", Error, "doc_id", "document doc_id is missing")
	}
	if doc.GetVersion() == "" {
		add("MDE002", Error, "version", "document version is missing")
	}

	enumIDs := set()
	for _, e := range doc.GetEnums() {
		enumIDs[e.GetTypeId()] = struct{}{}
	}

	seenDevice := map[string]bool{}
	for di, dev := range doc.GetDevices() {
		dpath := fmt.Sprintf("devices[%d]", di)
		if seenDevice[dev.GetDeviceId()] {
			add("MDE003", Error, dpath, fmt.Sprintf("duplicate device profile id %q", dev.GetDeviceId()))
		}
		seenDevice[dev.GetDeviceId()] = true

		seenPoint := map[string]bool{}
		type rng struct {
			space  moddefv1.AddressSpace
			lo, hi uint32
			path   string
		}
		var ranges []rng

		for bi, blk := range dev.GetBlocks() {
			for pi, pt := range blk.GetPoints() {
				ppath := fmt.Sprintf("%s.blocks[%d].points[%d](%s)", dpath, bi, pi, pt.GetPointId())

				if seenPoint[pt.GetPointId()] {
					add("MDE004", Error, ppath, fmt.Sprintf("duplicate point id %q in device", pt.GetPointId()))
				}
				seenPoint[pt.GetPointId()] = true

				m := pt.GetMapping()

				// §28.3 mapping rules (skip discovery/model-relative blocks)
				if m != nil && blk.GetDiscovery() == nil {
					space := m.GetSpace()
					if space == moddefv1.AddressSpace_ADDRESS_SPACE_UNSPECIFIED {
						space = blk.GetSpace()
					}
					length := m.GetLengthWords()
					width := length
					if width == 0 {
						width = 1
					}
					// MDE304: coil/discrete must not define length_words
					if (space == moddefv1.AddressSpace_COIL || space == moddefv1.AddressSpace_DISCRETE_INPUT) && length > 0 {
						add("MDE304", Error, ppath, "length_words must not be set on COIL/DISCRETE_INPUT mapping")
					}
					// MDE302: point within block range
					lo := m.GetOffset()
					hi := lo + width
					blo := blk.GetStartOffset()
					bhi := blo + blk.GetLengthWords()
					if blk.GetLengthWords() > 0 && (lo < blo || hi > bhi) {
						add("MDE302", Error, ppath, fmt.Sprintf("point range [%d,%d) falls outside block range [%d,%d)", lo, hi, blo, bhi))
					}
					// collect for overlap detection (registers only)
					if space == moddefv1.AddressSpace_INPUT_REGISTER || space == moddefv1.AddressSpace_HOLDING_REGISTER {
						if !blk.GetOverlay() {
							ranges = append(ranges, rng{space, lo, hi, ppath})
						}
					}
					// MDW001: multi-word missing order
					if length > 1 {
						if m.GetByteOrder() == moddefv1.ByteOrder_BYTE_ORDER_UNSPECIFIED ||
							m.GetWordOrder() == moddefv1.WordOrder_WORD_ORDER_UNSPECIFIED {
							add("MDW001", Warning, ppath, "multi-word value does not specify byte_order and word_order")
						}
					}
				}

				// §28.4 type rules
				lintValueType(pt.GetValueType(), enumIDs, ppath, add)
				if t := pt.GetTransform(); t != nil {
					if s := t.GetScale(); s != nil && s.GetDenominator() == 0 {
						add("MDE405", Error, ppath, "scale denominator is zero")
					}
					if o := t.GetOffset(); o != nil && o.GetDenominator() == 0 {
						add("MDE405", Error, ppath, "offset denominator is zero")
					}
				}
				if m != nil && m.GetComposed() != nil && m.GetComposed().GetBase() == 0 {
					add("MDE406", Error, ppath, "composed mapping base is zero")
				}

				// §28.6 measurand rules
				if meas := pt.GetMeasurand(); meas != nil && meas.GetBaseQuantity() != "" {
					bq := meas.GetBaseQuantity()
					if !has(knownBaseQuantities, bq) {
						add("MDE101", Error, ppath, fmt.Sprintf("unknown measurand base_quantity %q", bq))
					} else if u := pt.GetUnit(); u != "" {
						if allowed, ok := unitsByBase[bq]; ok && !contains(allowed, u) {
							add("MDE102", Error, ppath, fmt.Sprintf("unit %q incompatible with measurand %q", u, bq))
						}
					}
				}

				// §30.2 warnings
				if pt.GetDescription() == "" {
					add("MDW002", Warning, ppath, "missing description")
				}
				if u := pt.GetUnit(); u != "" && !has(knownUnits, u) {
					add("MDW101", Warning, ppath, fmt.Sprintf("unknown unit string %q", u))
				}
			}
		}

		// MDE301: overlapping register mappings within the device
		for i := 0; i < len(ranges); i++ {
			for j := i + 1; j < len(ranges); j++ {
				a, b := ranges[i], ranges[j]
				if a.space == b.space && a.lo < b.hi && b.lo < a.hi {
					add("MDE301", Error, a.path, fmt.Sprintf("register mapping overlaps %s", b.path))
				}
			}
		}
	}

	return r
}

func lintValueType(vt *moddefv1.ValueType, enumIDs map[string]struct{}, path string, add func(string, Severity, string, string)) {
	if vt == nil {
		return
	}
	if ref := vt.GetEnumRef(); ref != nil {
		if _, ok := enumIDs[ref.GetTypeId()]; !ok {
			add("MDE402", Error, path, fmt.Sprintf("enum reference %q does not resolve", ref.GetTypeId()))
		}
	}
	if arr := vt.GetArray(); arr != nil {
		lintValueType(arr.GetElementType(), enumIDs, path+".array", add)
	}
}

func set(items ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(items))
	for _, it := range items {
		m[it] = struct{}{}
	}
	return m
}

func has(m map[string]struct{}, k string) bool { _, ok := m[k]; return ok }

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if strings.EqualFold(v, x) {
			return true
		}
	}
	return false
}
