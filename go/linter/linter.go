// SPDX-License-Identifier: Apache-2.0

// Package linter validates a ModDef document against the rule registry
// (spec/clarifications.md §7). Local rules run on the document alone; rules
// that depend on resolved imports run when an *External symbol set is supplied
// (see go/resolve).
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

// External carries import-resolution results so the linter can check
// cross-document references. nil means "lint locally only".
type External struct {
	EnumIDs      map[string]bool
	StructIDs    map[string]bool
	MeasurandIDs map[string]bool
	// Catalog maps base_quantity -> canonical_unit from resolved measurand
	// packages. When non-empty it is the source of truth for MDE101/MDE102,
	// superseding the hardcoded mirror below.
	Catalog  map[string]string
	Imports  []string  // resolved import URIs
	Findings []Finding // MDE201–MDE204 from resolution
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

// Lint runs the implemented rules over a document. ext may be nil.
func Lint(doc *moddefv1.ModDefDocument, ext *External) Result {
	var r Result
	add := func(rule string, sev Severity, path, msg string) {
		r.Findings = append(r.Findings, Finding{rule, sev, msg, path})
	}

	// Surface resolution findings (MDE201–MDE204).
	if ext != nil {
		r.Findings = append(r.Findings, ext.Findings...)
	}

	// §28.1 Structural
	if doc.GetDocId() == "" {
		add("MDE001", Error, "doc_id", "document doc_id is missing")
	}
	if doc.GetVersion() == "" {
		add("MDE002", Error, "version", "document version is missing")
	}

	// Symbol sets (local + external) and local-duplicate detection (MDE005–007).
	enumIDs := dupCheck(typeIDs(doc.GetEnums(), func(e *moddefv1.EnumType) string { return e.GetTypeId() }),
		"MDE005", "enum", add)
	structIDs := dupCheck(typeIDs(doc.GetStructs(), func(s *moddefv1.StructType) string { return s.GetTypeId() }),
		"MDE006", "struct", add)
	measIDs := dupCheck(typeIDs(doc.GetMeasurands(), func(m *moddefv1.MeasurandDefinition) string { return m.GetMeasurandId() }),
		"MDE007", "measurand", add)
	if ext != nil {
		mergeSet(enumIDs, ext.EnumIDs)
		mergeSet(structIDs, ext.StructIDs)
		mergeSet(measIDs, ext.MeasurandIDs)
	}

	usedEnums := map[string]bool{}
	usedAliases := map[string]bool{}
	seenDevice := map[string]bool{}

	for di, dev := range doc.GetDevices() {
		dpath := fmt.Sprintf("devices[%d]", di)

		if seenDevice[dev.GetDeviceId()] {
			add("MDE003", Error, dpath, fmt.Sprintf("duplicate device profile id %q", dev.GetDeviceId()))
		}
		seenDevice[dev.GetDeviceId()] = true

		seenPoint := map[string]bool{}
		seenName := map[string]bool{}
		pointByID := map[string]*moddefv1.Point{}
		type rng struct {
			space    moddefv1.AddressSpace
			lo, hi   uint32
			path     string
			composed bool
		}
		var ranges []rng

		for bi, blk := range dev.GetBlocks() {
			for pi, pt := range blk.GetPoints() {
				ppath := fmt.Sprintf("%s.blocks[%d].points[%d](%s)", dpath, bi, pi, pt.GetPointId())

				if seenPoint[pt.GetPointId()] {
					add("MDE004", Error, ppath, fmt.Sprintf("duplicate point id %q in device", pt.GetPointId()))
				}
				seenPoint[pt.GetPointId()] = true
				pointByID[pt.GetPointId()] = pt

				if n := pt.GetName(); n != "" {
					if seenName[n] {
						add("MDW003", Warning, ppath, fmt.Sprintf("duplicate human-readable name %q", n))
					}
					seenName[n] = true
				}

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
					if (space == moddefv1.AddressSpace_COIL || space == moddefv1.AddressSpace_DISCRETE_INPUT) && length > 0 {
						add("MDE304", Error, ppath, "length_words must not be set on COIL/DISCRETE_INPUT mapping")
					}
					lo := m.GetOffset()
					hi := lo + width
					blo := blk.GetStartOffset()
					bhi := blo + blk.GetLengthWords()
					if blk.GetLengthWords() > 0 && (lo < blo || hi > bhi) {
						add("MDE302", Error, ppath, fmt.Sprintf("point range [%d,%d) falls outside block range [%d,%d)", lo, hi, blo, bhi))
					}
					if space == moddefv1.AddressSpace_INPUT_REGISTER || space == moddefv1.AddressSpace_HOLDING_REGISTER {
						if !blk.GetOverlay() {
							isComposed := m.GetComposed() != nil ||
								pt.GetStorageType() == moddefv1.StorageType_COMPOSED
							ranges = append(ranges, rng{space, lo, hi, ppath, isComposed})
						}
						// MDW301: a point offset that looks like an unconverted
						// 1-based Modicon address (3xxxx/4xxxx) rather than a
						// 0-based offset. Only flag it when the block itself is
						// based below that range — devices with native high
						// addressing (e.g. ABB's 0x8xxx holding offsets) declare
						// a high block start_offset and are not a mistake.
						if lo >= 30001 && blk.GetStartOffset() < 30001 {
							add("MDW301", Warning, ppath, fmt.Sprintf("offset %d looks like a 1-based Modicon address, not a 0-based offset", lo))
						}
					}
					if length > 1 {
						if m.GetByteOrder() == moddefv1.ByteOrder_BYTE_ORDER_UNSPECIFIED ||
							m.GetWordOrder() == moddefv1.WordOrder_WORD_ORDER_UNSPECIFIED {
							add("MDW001", Warning, ppath, "multi-word value does not specify byte_order and word_order")
						}
					}
				}

				// §28.4 type rules
				lintValueType(pt.GetValueType(), enumIDs, structIDs, ppath, add, usedEnums)
				if t := pt.GetTransform(); t != nil {
					if s := t.GetScale(); s != nil && s.GetDenominator() == 0 {
						add("MDE405", Error, ppath, "scale denominator is zero")
					}
					if o := t.GetOffset(); o != nil && o.GetDenominator() == 0 {
						add("MDE405", Error, ppath, "offset denominator is zero")
					}
				}
				if m != nil && m.GetComposed() != nil {
					if m.GetComposed().GetBase() == 0 {
						add("MDE406", Error, ppath, "composed mapping base is zero")
					}
					lintComposedMapping(m, ppath, add)
				}
				// MDE404: string storage must define length and encoding.
				if st := pt.GetStorageType(); st == moddefv1.StorageType_STRING_ASCII || st == moddefv1.StorageType_STRING_UTF8 {
					if m == nil || m.GetLengthWords() == 0 || m.GetStringEncoding() == nil {
						add("MDE404", Error, ppath, "string storage must define length_words and string_encoding")
					}
				}
				// MDE501: command points must define write semantics.
				if pt.GetAccess() == moddefv1.AccessMode_COMMAND && pt.GetWrite() == nil {
					add("MDE501", Error, ppath, "command point must define write semantics")
				}

				// §28.6 measurand rules
				if meas := pt.GetMeasurand(); meas != nil {
					if id := meas.GetMeasurandId(); id != "" {
						if al := aliasOf(id); al != "" {
							usedAliases[al] = true
						}
						if !measIDs[id] && (ext != nil || len(doc.GetImports()) == 0) {
							add("MDE104", Error, ppath, fmt.Sprintf("measurand reference %q does not resolve", id))
						}
					}
					if bq := meas.GetBaseQuantity(); bq != "" {
						useCatalog := ext != nil && len(ext.Catalog) > 0
						known := has(knownBaseQuantities, bq)
						if useCatalog {
							_, known = ext.Catalog[bq]
						}
						if !known {
							add("MDE101", Error, ppath, fmt.Sprintf("unknown measurand base_quantity %q", bq))
						} else if u := pt.GetUnit(); u != "" {
							if useCatalog {
								if canon := ext.Catalog[bq]; canon != "" && !unitsCompatible(u, canon) {
									add("MDE102", Error, ppath, fmt.Sprintf("unit %q incompatible with measurand %q (canonical %q)", u, bq, canon))
								}
							} else if allowed, ok := unitsByBase[bq]; ok && !contains(allowed, u) {
								add("MDE102", Error, ppath, fmt.Sprintf("unit %q incompatible with measurand %q", u, bq))
							}
						}
						// MDW104: phase reference on a non-phase quantity.
						if bq == "frequency" && meas.GetPhaseRef() != moddefv1.PhaseRef_PHASE_REF_UNSPECIFIED &&
							meas.GetPhaseRef() != moddefv1.PhaseRef_PHASE_NONE {
							add("MDW104", Warning, ppath, "phase reference used for a non-phase quantity (frequency)")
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

		// MDE301: overlapping register mappings within the device. Composed
		// points are exempt from overlapping each other: their parent mappings
		// are read windows over shared mantissa/exponent register pools (§14,
		// e.g. interleaved energy totals), not conflicting values.
		for i := 0; i < len(ranges); i++ {
			for j := i + 1; j < len(ranges); j++ {
				a, b := ranges[i], ranges[j]
				if a.space == b.space && a.lo < b.hi && b.lo < a.hi {
					if a.composed && b.composed {
						continue
					}
					add("MDE301", Error, a.path, fmt.Sprintf("register mapping overlaps %s", b.path))
				}
			}
		}

		// §28.7 MDE407 + §28.9 length_ref rules and §11.7 command validation
		// run after the point sweep so forward references resolve.
		lintDeviceRefs(dev, dpath, pointByID, add)
		lintCommands(dev, dpath, pointByID, enumIDs, structIDs, usedEnums, add)
	}

	// MDW402: locally-defined enum never referenced. Only meaningful for profile
	// documents — a pure library package exists precisely to export unused-here
	// definitions, so skip it when there are no devices.
	if len(doc.GetDevices()) > 0 {
		for _, e := range doc.GetEnums() {
			if !usedEnums[e.GetTypeId()] {
				add("MDW402", Warning, "enums", fmt.Sprintf("enum %q is defined but never used", e.GetTypeId()))
			}
		}
	}

	// MDW205: aliased import never referenced (needs resolution context).
	if ext != nil {
		for _, imp := range doc.GetImports() {
			if al := imp.GetAlias(); al != "" && !usedAliases[al] {
				add("MDW205", Warning, "imports", fmt.Sprintf("import %q (alias %q) is never used", imp.GetUri(), al))
			}
		}
	}

	return r
}

func lintValueType(vt *moddefv1.ValueType, enumIDs, structIDs map[string]bool, path string, add func(string, Severity, string, string), usedEnums map[string]bool) {
	if vt == nil {
		return
	}
	if ref := vt.GetEnumRef(); ref != nil {
		usedEnums[ref.GetTypeId()] = true
		if !enumIDs[ref.GetTypeId()] {
			add("MDE402", Error, path, fmt.Sprintf("enum reference %q does not resolve", ref.GetTypeId()))
		}
	}
	if ref := vt.GetStructRef(); ref != nil {
		if !structIDs[ref.GetTypeId()] {
			add("MDE403", Error, path, fmt.Sprintf("struct reference %q does not resolve", ref.GetTypeId()))
		}
	}
	if arr := vt.GetArray(); arr != nil {
		lintValueType(arr.GetElementType(), enumIDs, structIDs, path+".array", add, usedEnums)
	}
}

// lintComposedMapping validates §14 composed sub-mappings (v0.5): the parent
// mapping must declare the read window, each sub-mapping must fit inside it
// (offsets are window-relative), a bit window must fit its sub-mapping's
// width (MDE303), and mantissa/exponent must not overlap — either disjoint
// words, or disjoint bit windows over the same words (MDE408).
func lintComposedMapping(m *moddefv1.Mapping, ppath string, add func(string, Severity, string, string)) {
	c := m.GetComposed()
	parent := m.GetLengthWords()
	if parent == 0 {
		add("MDE408", Error, ppath, "composed mapping must declare length_words covering its sub-mappings")
	}

	type sub struct {
		name   string
		mp     *moddefv1.Mapping
		lo, hi uint32 // word range, relative to the parent window
	}
	var subs []sub
	for _, s := range []struct {
		name string
		mp   *moddefv1.Mapping
	}{{"mantissa", c.GetMantissa()}, {"exponent", c.GetExponent()}} {
		if s.mp == nil {
			continue
		}
		n := s.mp.GetLengthWords()
		if n == 0 {
			n = 1
		}
		subs = append(subs, sub{s.name, s.mp, s.mp.GetOffset(), s.mp.GetOffset() + n})
	}

	for _, s := range subs {
		if parent > 0 && s.hi > parent {
			add("MDE408", Error, ppath, fmt.Sprintf(
				"composed %s sub-mapping words [%d,%d) exceed the parent window of %d words (offsets are window-relative)",
				s.name, s.lo, s.hi, parent))
		}
		if bl := s.mp.GetBitLength(); bl > 0 {
			if width := (s.hi - s.lo) * 16; s.mp.GetBitOffset()+bl > width {
				add("MDE303", Error, ppath, fmt.Sprintf(
					"composed %s bit window [%d,%d) exceeds its %d-bit sub-mapping window",
					s.name, s.mp.GetBitOffset(), s.mp.GetBitOffset()+bl, width))
			}
		}
	}

	if len(subs) == 2 {
		a, b := subs[0], subs[1]
		if a.lo < b.hi && b.lo < a.hi { // word ranges overlap
			sameWords := a.lo == b.lo && a.hi == b.hi
			abl, bbl := a.mp.GetBitLength(), b.mp.GetBitLength()
			bitsDisjoint := abl > 0 && bbl > 0 &&
				(a.mp.GetBitOffset()+abl <= b.mp.GetBitOffset() ||
					b.mp.GetBitOffset()+bbl <= a.mp.GetBitOffset())
			if !sameWords || !bitsDisjoint {
				add("MDE408", Error, ppath,
					"composed mantissa and exponent overlap: they must address disjoint words, or disjoint bit windows of the same words")
			}
		}
	}
}

// lintDeviceRefs validates §28.7 in-profile point references (MDE407) for
// scale_ref / selector_ref / available_if / count_ref / length_ref, plus the
// §28.9 length_ref rules: integer target (MDE505) and acyclic graph (MDE506).
func lintDeviceRefs(dev *moddefv1.DeviceProfile, dpath string, points map[string]*moddefv1.Point, add func(string, Severity, string, string)) {
	lengthNext := map[string]string{} // point -> its length_ref target
	lengthPath := map[string]string{}

	for bi, blk := range dev.GetBlocks() {
		for pi, pt := range blk.GetPoints() {
			ppath := fmt.Sprintf("%s.blocks[%d].points[%d](%s)", dpath, bi, pi, pt.GetPointId())
			check := func(kind, id string) {
				if id != "" && points[id] == nil {
					add("MDE407", Error, ppath, fmt.Sprintf("%s target %q does not resolve to a point in this device profile", kind, id))
				}
			}
			check("scale_ref", pt.GetTransform().GetScaleRef().GetPointId())
			check("selector_ref", pt.GetSelectorRef().GetPointId())
			check("available_if", pt.GetAvailableIf().GetPointId())
			check("count_ref", pt.GetValueType().GetArray().GetCountRef().GetPointId())
			if lr := pt.GetMapping().GetLengthRef(); lr != nil {
				check("length_ref", lr.GetPointId())
				if tgt := points[lr.GetPointId()]; tgt != nil {
					if !isIntegerPoint(tgt) {
						add("MDE505", Error, ppath, fmt.Sprintf("length_ref target %q does not decode to an integer primitive", lr.GetPointId()))
					}
					lengthNext[pt.GetPointId()] = lr.GetPointId()
					lengthPath[pt.GetPointId()] = ppath
				}
			}
		}
	}

	// MDE506: the length_ref graph must be acyclic (each node has at most one
	// successor, so following the chain from each start suffices).
	for _, blk := range dev.GetBlocks() {
		for _, pt := range blk.GetPoints() {
			start := pt.GetPointId()
			if lengthNext[start] == "" {
				continue
			}
			seen := map[string]bool{start: true}
			for cur := lengthNext[start]; cur != ""; cur = lengthNext[cur] {
				if cur == start {
					add("MDE506", Error, lengthPath[start], fmt.Sprintf("cyclic length_ref involving %q", start))
					break
				}
				if seen[cur] {
					break // cycle not through start; reported from its own start
				}
				seen[cur] = true
			}
		}
	}
}

// isIntegerPoint reports whether a point decodes to an integer primitive
// (MDE505). An explicit non-integer value_type disqualifies it; with no
// value_type set, integer storage qualifies.
func isIntegerPoint(pt *moddefv1.Point) bool {
	if vt := pt.GetValueType(); vt.GetKind() != nil {
		switch vt.GetPrimitive() {
		case moddefv1.PrimitiveType_INT32, moddefv1.PrimitiveType_UINT32,
			moddefv1.PrimitiveType_INT64, moddefv1.PrimitiveType_UINT64:
			return true
		}
		return false
	}
	switch pt.GetStorageType() {
	case moddefv1.StorageType_U16, moddefv1.StorageType_S16,
		moddefv1.StorageType_U32, moddefv1.StorageType_S32,
		moddefv1.StorageType_U64, moddefv1.StorageType_S64,
		moddefv1.StorageType_U24, moddefv1.StorageType_U48, moddefv1.StorageType_S48:
		return true
	}
	return false
}

// lintCommands validates §11.7 commands per §28.9: unique ids (MDE502),
// resolvable step/result references (MDE503), required params written
// (MDE504), structurally valid poll conditions (MDE507), no writes to
// READ_ONLY points (MDE508), and at least one result (MDW501).
func lintCommands(dev *moddefv1.DeviceProfile, dpath string, points map[string]*moddefv1.Point, enumIDs, structIDs map[string]bool, usedEnums map[string]bool, add func(string, Severity, string, string)) {
	seenCmd := map[string]bool{}
	for ci, cmd := range dev.GetCommands() {
		cpath := fmt.Sprintf("%s.commands[%d](%s)", dpath, ci, cmd.GetCommandId())

		if id := cmd.GetCommandId(); id != "" {
			if seenCmd[id] {
				add("MDE502", Error, cpath, fmt.Sprintf("duplicate command id %q in device", id))
			}
			seenCmd[id] = true
		}

		params := map[string]bool{}
		for _, p := range cmd.GetParams() {
			params[p.GetField()] = true
			lintValueType(p.GetValueType(), enumIDs, structIDs, cpath+".params("+p.GetField()+")", add, usedEnums)
		}

		written := map[string]bool{}
		bindings := map[string]bool{}
		for si, st := range cmd.GetSteps() {
			spath := fmt.Sprintf("%s.steps[%d](%s)", cpath, si, st.GetName())
			switch {
			case st.GetWrite() != nil:
				w := st.GetWrite()
				if p := w.GetParam(); p != "" {
					if !params[p] {
						add("MDE503", Error, spath, fmt.Sprintf("write step param %q does not resolve to a command param", p))
					}
					written[p] = true
				} else if tr := w.GetTrigger(); tr != nil {
					tgt := points[tr.GetPointId()]
					if tgt == nil {
						add("MDE503", Error, spath, fmt.Sprintf("trigger point %q does not resolve to a point in this device profile", tr.GetPointId()))
					} else if tgt.GetAccess() == moddefv1.AccessMode_READ_ONLY {
						add("MDE508", Error, spath, fmt.Sprintf("write step targets READ_ONLY point %q", tr.GetPointId()))
					}
				} else {
					add("MDE503", Error, spath, "write step sets neither param nor trigger")
				}
			case st.GetPoll() != nil:
				p := st.GetPoll()
				if points[p.GetPointId()] == nil {
					add("MDE503", Error, spath, fmt.Sprintf("poll point %q does not resolve to a point in this device profile", p.GetPointId()))
				}
				lintCondition(p.GetUntil(), spath, add)
			case st.GetRead() != nil:
				rd := st.GetRead()
				if points[rd.GetPointId()] == nil {
					add("MDE503", Error, spath, fmt.Sprintf("read point %q does not resolve to a point in this device profile", rd.GetPointId()))
				}
				if rd.GetInto() != "" {
					bindings[rd.GetInto()] = true
				}
			default:
				add("MDE503", Error, spath, "step sets none of write/poll/read")
			}
		}

		for _, p := range cmd.GetParams() {
			if p.GetRequired() && !written[p.GetField()] {
				add("MDE504", Error, cpath, fmt.Sprintf("required param %q is never written by a step", p.GetField()))
			}
		}

		for ri, res := range cmd.GetResults() {
			rpath := fmt.Sprintf("%s.results[%d](%s)", cpath, ri, res.GetField())
			if from := res.GetFrom(); from == "" || (!bindings[from] && points[from] == nil) {
				add("MDE503", Error, rpath, fmt.Sprintf("result source %q does not resolve to a read-step binding or point", from))
			}
			lintValueType(res.GetValueType(), enumIDs, structIDs, rpath, add, usedEnums)
			if ref := res.GetEnumRef(); ref != nil {
				usedEnums[ref.GetTypeId()] = true
				if !enumIDs[ref.GetTypeId()] {
					add("MDE402", Error, rpath, fmt.Sprintf("enum reference %q does not resolve", ref.GetTypeId()))
				}
			}
		}
		if len(cmd.GetResults()) == 0 {
			add("MDW501", Warning, cpath, "command declares no results")
		}
	}
}

// lintCondition validates a poll exit condition per its op (MDE507).
func lintCondition(c *moddefv1.Condition, path string, add func(string, Severity, string, string)) {
	if c == nil || c.GetOp() == moddefv1.ConditionOp_CONDITION_OP_UNSPECIFIED {
		add("MDE507", Error, path, "poll step must set an until condition with an op")
		return
	}
	switch c.GetOp() {
	case moddefv1.ConditionOp_MASK:
		if c.GetMask() == 0 {
			add("MDE507", Error, path, "MASK condition must set a non-zero mask")
		}
	case moddefv1.ConditionOp_RANGE:
		if c.GetMin() > c.GetMax() {
			add("MDE507", Error, path, "RANGE condition has min > max")
		}
	}
}

// typeIDs returns the list of ids extracted by f.
func typeIDs[T any](items []T, f func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, f(it))
	}
	return out
}

// dupCheck builds a presence set and reports duplicates via rule.
func dupCheck(ids []string, rule, kind string, add func(string, Severity, string, string)) map[string]bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if seen[id] {
			add(rule, Error, kind+"s", fmt.Sprintf("duplicate %s id %q", kind, id))
		}
		seen[id] = true
	}
	return seen
}

func mergeSet(dst, src map[string]bool) {
	for k := range src {
		dst[k] = true
	}
}

func aliasOf(qualified string) string {
	if i := strings.IndexByte(qualified, ':'); i > 0 {
		return qualified[:i]
	}
	return ""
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
	"voltage":              {"V", "kV", "mV"},
	"battery_voltage":      {"V", "kV", "mV"},
	"pv_voltage":           {"V", "kV", "mV"},
	"dc_bus_voltage":       {"V", "kV", "mV"},
	"current":              {"A", "mA", "kA"},
	"battery_current":      {"A", "mA", "kA"},
	"pv_current":           {"A", "mA", "kA"},
	"active_power":         {"W", "kW", "MW"},
	"battery_power":        {"W", "kW", "MW"},
	"pv_power":             {"W", "kW", "MW"},
	"reactive_power":       {"var", "kvar", "Mvar"},
	"apparent_power":       {"VA", "kVA", "MVA"},
	"energy_active":        {"Wh", "kWh", "MWh"},
	"energy_reactive":      {"varh", "kvarh"},
	"energy_apparent":      {"VAh", "kVAh"},
	"frequency":            {"Hz"},
	"temperature":          {"degC", "K"},
	"inverter_temperature": {"degC", "K"},
	"state_of_charge":      {"%"},
	"state_of_health":      {"%"},
	"power_factor":         {"1", ""},
}

// knownUnits is the set of recognized unit strings (spec §10.3).
var knownUnits = set(
	"V", "kV", "mV", "A", "mA", "kA", "W", "kW", "MW", "var", "kvar", "Mvar",
	"VA", "kVA", "MVA", "Wh", "kWh", "MWh", "varh", "kvarh", "VAh", "kVAh",
	"Hz", "%", "degC", "K", "Ohm", "uF", "1", "s", "ms", "min", "h",
)

// unitFamilies groups units that measure the same quantity (SI-prefixed and
// recognized equivalents). Two units are compatible iff they share a family.
var unitFamilies = [][]string{
	{"V", "kV", "mV"},
	{"A", "mA", "kA"},
	{"W", "kW", "MW"},
	{"var", "kvar", "Mvar"},
	{"VA", "kVA", "MVA"},
	{"Wh", "kWh", "MWh"},
	{"varh", "kvarh"},
	{"VAh", "kVAh"},
	{"Hz"},
	{"%"},
	{"degC", "K"},
	{"1", ""},
	{"Ohm"},
	{"uF"},
}

var unitFamily = func() map[string]int {
	m := map[string]int{}
	for i, fam := range unitFamilies {
		for _, u := range fam {
			m[u] = i
		}
	}
	return m
}()

// unitsCompatible reports whether a point unit is compatible with a canonical
// unit: same family if both are known, else exact (case-insensitive) equality.
func unitsCompatible(a, canonical string) bool {
	fa, oka := unitFamily[a]
	fb, okb := unitFamily[canonical]
	if oka && okb {
		return fa == fb
	}
	return strings.EqualFold(a, canonical)
}

// KnownBaseQuantities returns the linter's built-in base-quantity set (a mirror
// of stdlib:measurands used when imports are not resolved).
func KnownBaseQuantities() map[string]bool {
	out := make(map[string]bool, len(knownBaseQuantities))
	for k := range knownBaseQuantities {
		out[k] = true
	}
	return out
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
