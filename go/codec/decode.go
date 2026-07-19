// SPDX-License-Identifier: Apache-2.0

// Package codec decodes raw Modbus register data into typed values according
// to a ModDef Point (spec §10 transform pipeline). It implements the v0.4
// decode surface that the gap analysis identified as essential: byte/word
// order, static and register-referenced scaling (scale_ref POW10/MULTIPLY),
// offsets, unavailable/sentinel values, flag sets, date/time, composed
// mantissa/exponent values, BCD, and bit/register fields.
package codec

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"time"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// Unavailable is returned when a raw value matches one of a point's na_values.
type Unavailable struct {
	Meaning string
}

// Context carries cross-point data needed during decode — currently the decoded
// integer values of points referenced by scale_ref / selector_ref.
type Context struct {
	Refs map[string]int64
}

func (c *Context) ref(id string) (int64, bool) {
	if c == nil || c.Refs == nil {
		return 0, false
	}
	v, ok := c.Refs[id]
	return v, ok
}

// DecodePoint decodes the registers for a point into a typed value. The result
// is one of: bool, int64, uint64, float64, *big.Rat, string, []byte, []string
// (flags), time.Time, map[string]any (bit/register fields), or Unavailable.
func DecodePoint(p *moddefv1.Point, regs []uint16, ctx *Context) (any, error) {
	m := p.GetMapping()

	// Composed (mantissa * base^exponent) is decoded from sub-mappings.
	if p.GetStorageType() == moddefv1.StorageType_COMPOSED || (m != nil && m.GetComposed() != nil) {
		return decodeComposed(m.GetComposed(), regs)
	}

	be := p.GetMapping().GetByteOrder() != moddefv1.ByteOrder_LITTLE_ENDIAN
	wbe := p.GetMapping().GetWordOrder() != moddefv1.WordOrder_WORD_LITTLE_ENDIAN
	bytes := assemble(regs, be, wbe)

	// Flag sets: collect names of set bits.
	if fl := p.GetValueType().GetFlags(); fl != nil {
		return decodeFlags(bytes, fl), nil
	}

	// Bit / register fields: decode each sub-field from the window.
	if len(p.GetFields()) > 0 || len(p.GetBitFields()) > 0 {
		return decodeFields(p, bytes), nil
	}

	st := p.GetStorageType()

	// Strings / raw bytes.
	switch st {
	case moddefv1.StorageType_STRING_ASCII, moddefv1.StorageType_STRING_UTF8:
		return decodeString(bytes, p.GetMapping().GetStringEncoding()), nil
	case moddefv1.StorageType_BYTES_RAW:
		return append([]byte(nil), bytes...), nil
	}

	// Floats decode straight from IEEE bytes.
	if st == moddefv1.StorageType_IEEE754_F32 {
		return applyFloatScale(float64(math.Float32frombits(uint32(decodeUint(lastN(bytes, 4))))), p), nil
	}
	if st == moddefv1.StorageType_IEEE754_F64 {
		return applyFloatScale(math.Float64frombits(decodeUint(lastN(bytes, 8))), p), nil
	}

	// Integer-backed value.
	bits := storageBits(st, len(regs))
	raw := decodeUint(bytes)
	if bits < 64 {
		raw &= (uint64(1) << bits) - 1
	}

	// Sentinel / unavailable check on the raw integer.
	for _, na := range p.GetNaValues() {
		if uint64(na.GetRaw())&maskFor(bits) == raw&maskFor(bits) {
			return Unavailable{Meaning: na.GetMeaning()}, nil
		}
	}

	if st == moddefv1.StorageType_BCD {
		return bcdToInt(bytes), nil
	}

	signed := isSigned(st)
	var rawInt int64
	if signed {
		rawInt = signExtend(raw, bits)
	} else {
		rawInt = int64(raw) // for unsigned within int64 range
	}

	switch p.GetValueType().GetPrimitive() {
	case moddefv1.PrimitiveType_BOOL:
		return raw != 0, nil
	case moddefv1.PrimitiveType_DATETIME:
		return decodeDateTime(raw, p.GetDatetime()), nil
	case moddefv1.PrimitiveType_DECIMAL, moddefv1.PrimitiveType_FLOAT32, moddefv1.PrimitiveType_FLOAT64:
		return applyScale(rawInt, signed, raw, p, ctx)
	case moddefv1.PrimitiveType_UINT32, moddefv1.PrimitiveType_UINT64:
		return raw, nil
	case moddefv1.PrimitiveType_INT32, moddefv1.PrimitiveType_INT64:
		if signed {
			return rawInt, nil
		}
		return int64(raw), nil
	default:
		// No primitive declared (e.g. enum_ref) — return the raw integer; the
		// caller maps it via the referenced enum. Signed if the storage is.
		if signed {
			return rawInt, nil
		}
		return raw, nil
	}
}

// applyScale applies the §10 transform (static rational or register-referenced)
// and offset, returning an exact *big.Rat.
func applyScale(rawInt int64, signed bool, rawU uint64, p *moddefv1.Point, ctx *Context) (any, error) {
	r := new(big.Rat)
	if signed {
		r.SetInt64(rawInt)
	} else {
		r.SetInt(new(big.Int).SetUint64(rawU))
	}

	// §10.5: value/scale/unit selected by another register. When the selector
	// value is resolved and a case matches, the case's scale/offset replaces
	// the point's own transform.
	if sel := p.GetSelectorRef(); sel != nil {
		if key, ok := ctx.ref(sel.GetPointId()); ok {
			if c, ok := sel.GetCases()[key]; ok {
				if sc := c.GetScale(); sc != nil && sc.GetDenominator() != 0 {
					r.Mul(r, big.NewRat(sc.GetNumerator(), sc.GetDenominator()))
				}
				if o := c.GetOffset(); o != nil && o.GetDenominator() != 0 {
					r.Add(r, big.NewRat(o.GetNumerator(), o.GetDenominator()))
				}
				return r, nil
			}
		}
	}

	t := p.GetTransform()
	if t == nil {
		return r, nil
	}

	if sr := t.GetScaleRef(); sr != nil {
		ref, ok := ctx.ref(sr.GetPointId())
		if !ok {
			return nil, fmt.Errorf("scale_ref %q not resolved in context", sr.GetPointId())
		}
		switch sr.GetMode() {
		case moddefv1.ScaleMode_POW10:
			r.Mul(r, pow10(ref))
		case moddefv1.ScaleMode_MULTIPLY:
			den := sr.GetDenominator()
			if den == 0 {
				den = 1
			}
			r.Mul(r, big.NewRat(ref, den))
		default:
			return nil, fmt.Errorf("unknown scale_ref mode")
		}
	} else if s := t.GetScale(); s != nil {
		if s.GetDenominator() == 0 {
			return nil, fmt.Errorf("scale denominator is zero")
		}
		r.Mul(r, big.NewRat(s.GetNumerator(), s.GetDenominator()))
	}

	if o := t.GetOffset(); o != nil && o.GetDenominator() != 0 {
		r.Add(r, big.NewRat(o.GetNumerator(), o.GetDenominator()))
	}
	return r, nil
}

func applyFloatScale(f float64, p *moddefv1.Point) float64 {
	t := p.GetTransform()
	if t == nil {
		return f
	}
	if s := t.GetScale(); s != nil && s.GetDenominator() != 0 {
		f = f * float64(s.GetNumerator()) / float64(s.GetDenominator())
	}
	if o := t.GetOffset(); o != nil && o.GetDenominator() != 0 {
		f += float64(o.GetNumerator()) / float64(o.GetDenominator())
	}
	return f
}

func decodeComposed(c *moddefv1.ComposedMapping, regs []uint16) (any, error) {
	if c == nil {
		return nil, fmt.Errorf("composed mapping missing")
	}
	if c.GetBase() == 0 {
		return nil, fmt.Errorf("composed base is zero")
	}
	mant := decodeSubInt(c.GetMantissa(), regs)
	exp := decodeSubInt(c.GetExponent(), regs)
	// value = mantissa * base^exponent
	r := new(big.Rat).SetInt64(mant)
	b := big.NewRat(c.GetBase(), 1)
	if exp >= 0 {
		for i := int64(0); i < exp; i++ {
			r.Mul(r, b)
		}
	} else {
		for i := int64(0); i < -exp; i++ {
			r.Quo(r, b)
		}
	}
	return r, nil
}

// decodeSubInt decodes a single integer from a sub-mapping (word offset
// relative to the supplied register window). When the sub-mapping sets a bit
// window (bit_length > 0), the value is bits
// [bit_offset, bit_offset+bit_length) of the assembled window and sign
// extension uses bit_length — the §14 embedded decade exponent, where
// mantissa and exponent share a word (Iskra T5/T6, Eaton PXM). Signedness
// comes from the sub-mapping's storage_type; absent one, the value is signed
// (the pre-v0.5 behavior).
func decodeSubInt(m *moddefv1.Mapping, regs []uint16) int64 {
	if m == nil {
		return 0
	}
	idx := int(m.GetOffset())
	n := int(m.GetLengthWords())
	if n == 0 {
		n = 1
	}
	if idx+n > len(regs) {
		return 0
	}
	be := m.GetByteOrder() != moddefv1.ByteOrder_LITTLE_ENDIAN
	wbe := m.GetWordOrder() != moddefv1.WordOrder_WORD_LITTLE_ENDIAN
	raw := decodeUint(assemble(regs[idx:idx+n], be, wbe))

	st := m.GetStorageType()
	bits := n * 16
	if st != moddefv1.StorageType_STORAGE_TYPE_UNSPECIFIED {
		bits = storageBits(st, n)
	}
	if bl := int(m.GetBitLength()); bl > 0 {
		raw = (raw >> uint(m.GetBitOffset())) & maskFor(bl)
		bits = bl
	}
	if st == moddefv1.StorageType_STORAGE_TYPE_UNSPECIFIED || isSigned(st) {
		return signExtend(raw, bits)
	}
	if bits < 64 {
		raw &= maskFor(bits)
	}
	return int64(raw)
}

func decodeFlags(bytes []byte, fl *moddefv1.FlagSet) []string {
	raw := decodeUint(bytes)
	var out []string
	idxs := make([]int, 0, len(fl.GetBits()))
	for bit := range fl.GetBits() {
		idxs = append(idxs, int(bit))
	}
	sort.Ints(idxs)
	for _, bit := range idxs {
		if raw&(uint64(1)<<uint(bit)) != 0 {
			out = append(out, fl.GetBits()[uint32(bit)])
		}
	}
	return out
}

func decodeFields(p *moddefv1.Point, bytes []byte) map[string]any {
	raw := decodeUint(bytes)
	out := map[string]any{}
	extract := func(off, length uint32) uint64 {
		mask := (uint64(1) << uint(length)) - 1
		return (raw >> uint(off)) & mask
	}
	for _, f := range p.GetBitFields() {
		out[f.GetFieldId()] = extract(f.GetBitOffset(), f.GetBitLength())
	}
	for _, f := range p.GetFields() {
		out[f.GetFieldId()] = extract(f.GetBitOffset(), f.GetBitLength())
	}
	return out
}

func decodeString(bytes []byte, enc *moddefv1.StringEncoding) string {
	end := len(bytes)
	if enc.GetTermination() == moddefv1.Termination_NULL_TERMINATED {
		if i := indexByte(bytes, 0); i >= 0 {
			end = i
		}
	}
	b := bytes[:end]
	switch enc.GetPadding() {
	case moddefv1.Padding_PADDING_NULL:
		b = trimRight(b, 0)
	case moddefv1.Padding_PADDING_SPACE:
		b = trimRight(b, ' ')
	}
	return string(b)
}

func decodeDateTime(raw uint64, spec *moddefv1.DateTimeSpec) time.Time {
	switch spec.GetEncoding() {
	case moddefv1.DateTimeEncoding_EPOCH_MS:
		return time.Unix(0, int64(raw)*int64(time.Millisecond)).UTC()
	default: // EPOCH_S and unspecified
		return time.Unix(int64(raw), 0).UTC()
	}
}

// --- low-level helpers ---------------------------------------------------- //

// assemble normalizes register words into a big-endian byte slice honoring
// byte order (within a word) and word order (across words).
func assemble(regs []uint16, byteBig, wordBig bool) []byte {
	ws := append([]uint16(nil), regs...)
	if !wordBig {
		for i, j := 0, len(ws)-1; i < j; i, j = i+1, j-1 {
			ws[i], ws[j] = ws[j], ws[i]
		}
	}
	out := make([]byte, 0, len(ws)*2)
	for _, w := range ws {
		hi, lo := byte(w>>8), byte(w)
		if byteBig {
			out = append(out, hi, lo)
		} else {
			out = append(out, lo, hi)
		}
	}
	return out
}

func decodeUint(b []byte) uint64 {
	var v uint64
	for _, x := range b {
		v = v<<8 | uint64(x)
	}
	return v
}

func lastN(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return b[len(b)-n:]
}

func signExtend(v uint64, bits int) int64 {
	if bits >= 64 {
		return int64(v)
	}
	signBit := uint64(1) << uint(bits-1)
	if v&signBit != 0 {
		return int64(v | ^((uint64(1) << uint(bits)) - 1))
	}
	return int64(v)
}

func maskFor(bits int) uint64 {
	if bits >= 64 {
		return ^uint64(0)
	}
	return (uint64(1) << uint(bits)) - 1
}

func pow10(n int64) *big.Rat {
	ten := big.NewInt(10)
	p := new(big.Int).Exp(ten, big.NewInt(abs64(n)), nil)
	if n >= 0 {
		return new(big.Rat).SetInt(p)
	}
	return new(big.Rat).SetFrac(big.NewInt(1), p)
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func bcdToInt(b []byte) int64 {
	var v int64
	for _, x := range b {
		hi, lo := int64(x>>4), int64(x&0x0f)
		v = v*100 + hi*10 + lo
	}
	return v
}

func storageBits(st moddefv1.StorageType, words int) int {
	switch st {
	case moddefv1.StorageType_BIT:
		return 1
	case moddefv1.StorageType_U16, moddefv1.StorageType_S16:
		return 16
	case moddefv1.StorageType_U24:
		return 24
	case moddefv1.StorageType_U32, moddefv1.StorageType_S32:
		return 32
	case moddefv1.StorageType_U48, moddefv1.StorageType_S48:
		return 48
	case moddefv1.StorageType_U64, moddefv1.StorageType_S64:
		return 64
	default:
		if words <= 0 {
			return 16
		}
		if words*16 > 64 {
			return 64
		}
		return words * 16
	}
}

func isSigned(st moddefv1.StorageType) bool {
	switch st {
	case moddefv1.StorageType_S16, moddefv1.StorageType_S32,
		moddefv1.StorageType_S48, moddefv1.StorageType_S64:
		return true
	}
	return false
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func trimRight(b []byte, c byte) []byte {
	end := len(b)
	for end > 0 && b[end-1] == c {
		end--
	}
	return b[:end]
}
