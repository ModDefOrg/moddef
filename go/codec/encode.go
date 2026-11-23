// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"fmt"
	"math"
	"math/big"
	"time"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// EncodePoint is the inverse of DecodePoint: it serializes a typed value into
// register words per the point's mapping and (inverse) transform. It accepts
// the value kinds DecodePoint produces (bool, int64, uint64, float64,
// *big.Rat, string, []byte, []string, time.Time).
//
// Composed values, register-field structs, and selector_ref are read-oriented
// and not supported for encode.
func EncodePoint(p *moddefv1.Point, v any, ctx *Context) ([]uint16, error) {
	st := p.GetStorageType()
	m := p.GetMapping()
	byteBig := m.GetByteOrder() != moddefv1.ByteOrder_LITTLE_ENDIAN
	wordBig := m.GetWordOrder() != moddefv1.WordOrder_WORD_LITTLE_ENDIAN

	switch st {
	case moddefv1.StorageType_COMPOSED:
		return nil, fmt.Errorf("encode: composed values are not writable")
	case moddefv1.StorageType_STRING_ASCII, moddefv1.StorageType_STRING_UTF8:
		return encodeString(v, words(p, st), byteBig, wordBig)
	case moddefv1.StorageType_BYTES_RAW:
		b, ok := v.([]byte)
		if !ok {
			return nil, fmt.Errorf("encode: BYTES_RAW expects []byte, got %T", v)
		}
		return bytesToWords(padBytes(b, words(p, st)*2), byteBig, wordBig), nil
	case moddefv1.StorageType_IEEE754_F32:
		return uintToWords(uint64(math.Float32bits(float32(toFloat(v)))), 2, byteBig, wordBig), nil
	case moddefv1.StorageType_IEEE754_F64:
		return uintToWords(math.Float64bits(toFloat(v)), 4, byteBig, wordBig), nil
	}

	if fl := p.GetValueType().GetFlags(); fl != nil {
		names, ok := v.([]string)
		if !ok {
			return nil, fmt.Errorf("encode: FLAGS expects []string, got %T", v)
		}
		return uintToWords(encodeFlags(names, fl), words(p, st), byteBig, wordBig), nil
	}

	bits := storageBits(st, words(p, st))
	var raw uint64
	switch p.GetValueType().GetPrimitive() {
	case moddefv1.PrimitiveType_BOOL:
		// Accept integers too: a BOOL point with allowed_values [0, 1] hands
		// the writer int64 choices, and silently encoding those as false
		// turned every "1" into a write of 0.
		if b, ok := v.(bool); ok {
			if b {
				raw = 1
			}
		} else if iv, err := toInt(v); err == nil {
			if iv != 0 {
				raw = 1
			}
		} else {
			return nil, fmt.Errorf("encode: BOOL expects bool or integer, got %T", v)
		}
	case moddefv1.PrimitiveType_DATETIME:
		raw = encodeDateTime(v, p.GetDatetime())
	case moddefv1.PrimitiveType_DECIMAL, moddefv1.PrimitiveType_FLOAT32, moddefv1.PrimitiveType_FLOAT64:
		r, err := encodeScaled(v, p, ctx)
		if err != nil {
			return nil, err
		}
		raw = uint64(r) & maskFor(bits)
	default:
		iv, err := toInt(v)
		if err != nil {
			return nil, err
		}
		raw = uint64(iv) & maskFor(bits)
	}

	if st == moddefv1.StorageType_BCD {
		raw = intToBCD(int64(raw))
	}
	return uintToWords(raw, words(p, st), byteBig, wordBig), nil
}

// encodeScaled inverts the transform pipeline: raw = (value - offset) / scale.
func encodeScaled(v any, p *moddefv1.Point, ctx *Context) (int64, error) {
	val := toRat(v)
	t := p.GetTransform()
	if t != nil {
		if o := t.GetOffset(); o != nil && o.GetDenominator() != 0 {
			val = new(big.Rat).Sub(val, big.NewRat(o.GetNumerator(), o.GetDenominator()))
		}
		if sr := t.GetScaleRef(); sr != nil {
			ref, ok := ctx.ref(sr.GetPointId())
			if !ok {
				return 0, fmt.Errorf("encode: scale_ref %q not resolved", sr.GetPointId())
			}
			switch sr.GetMode() {
			case moddefv1.ScaleMode_POW10:
				val = new(big.Rat).Quo(val, pow10(ref)) // / 10^sf
			case moddefv1.ScaleMode_MULTIPLY:
				den := sr.GetDenominator()
				if den == 0 {
					den = 1
				}
				val = new(big.Rat).Quo(val, big.NewRat(ref, den))
			}
		} else if s := t.GetScale(); s != nil && s.GetDenominator() != 0 {
			val = new(big.Rat).Quo(val, big.NewRat(s.GetNumerator(), s.GetDenominator()))
		}
	}
	return ratRound(val), nil
}

func encodeFlags(names []string, fl *moddefv1.FlagSet) uint64 {
	rev := map[string]uint32{}
	for bit, name := range fl.GetBits() {
		rev[name] = bit
	}
	var raw uint64
	for _, n := range names {
		if bit, ok := rev[n]; ok {
			raw |= uint64(1) << uint(bit)
		}
	}
	return raw
}

func encodeDateTime(v any, spec *moddefv1.DateTimeSpec) uint64 {
	tm, ok := v.(time.Time)
	if !ok {
		return 0
	}
	if spec.GetEncoding() == moddefv1.DateTimeEncoding_EPOCH_MS {
		return uint64(tm.UnixMilli())
	}
	return uint64(tm.Unix())
}

func encodeString(v any, nwords int, byteBig, wordBig bool) ([]uint16, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("encode: string expects string, got %T", v)
	}
	return bytesToWords(padBytes([]byte(s), nwords*2), byteBig, wordBig), nil
}

// --- helpers -------------------------------------------------------------- //

func words(p *moddefv1.Point, st moddefv1.StorageType) int {
	if n := int(p.GetMapping().GetLengthWords()); n > 0 {
		return n
	}
	bits := storageBits(st, 1)
	w := (bits + 15) / 16
	if w < 1 {
		w = 1
	}
	return w
}

// uintToWords splits a raw integer into nwords registers (inverse of assemble).
func uintToWords(raw uint64, nwords int, byteBig, wordBig bool) []uint16 {
	b := make([]byte, nwords*2)
	for i := nwords*2 - 1; i >= 0; i-- {
		b[i] = byte(raw)
		raw >>= 8
	}
	return bytesToWords(b, byteBig, wordBig)
}

// bytesToWords packs a big-endian byte slice (len 2*nwords) into registers,
// applying byte order within each word and word order across words.
func bytesToWords(b []byte, byteBig, wordBig bool) []uint16 {
	n := len(b) / 2
	out := make([]uint16, n)
	for i := 0; i < n; i++ {
		hi, lo := b[2*i], b[2*i+1]
		if !byteBig {
			hi, lo = lo, hi
		}
		out[i] = uint16(hi)<<8 | uint16(lo)
	}
	if !wordBig {
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
	}
	return out
}

func padBytes(b []byte, n int) []byte {
	if len(b) >= n {
		return b[:n]
	}
	return append(append([]byte(nil), b...), make([]byte, n-len(b))...)
}

func intToBCD(v int64) uint64 {
	var raw uint64
	var shift uint
	for v > 0 {
		digit := uint64(v % 10)
		raw |= digit << shift
		shift += 4
		v /= 10
	}
	return raw
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case float32:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case *big.Rat:
		f, _ := x.Float64()
		return f
	default:
		return 0
	}
}

func toRat(v any) *big.Rat {
	switch x := v.(type) {
	case *big.Rat:
		return new(big.Rat).Set(x)
	case int64:
		return new(big.Rat).SetInt64(x)
	case uint64:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(x))
	case float64:
		r := new(big.Rat)
		r.SetFloat64(x)
		return r
	default:
		return new(big.Rat)
	}
}

func toInt(v any) (int64, error) {
	switch x := v.(type) {
	case int64:
		return x, nil
	case uint64:
		return int64(x), nil
	case int:
		return int64(x), nil
	case *big.Rat:
		return ratRound(x), nil
	default:
		return 0, fmt.Errorf("encode: cannot convert %T to integer", v)
	}
}

// ratRound rounds a *big.Rat to the nearest integer (half away from zero).
func ratRound(r *big.Rat) int64 {
	num := new(big.Int).Set(r.Num())
	den := r.Denom()
	half := new(big.Int).Quo(den, big.NewInt(2))
	if num.Sign() >= 0 {
		num.Add(num, half)
	} else {
		num.Sub(num, half)
	}
	q := new(big.Int).Quo(num, den)
	return q.Int64()
}
