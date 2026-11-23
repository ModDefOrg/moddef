// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	moddefv1 "github.com/ModDefOrg/moddef/go/genpb/moddef/v1"
)

// parseValue converts user text into a value codec.EncodePoint accepts for a
// point or command param with the given value and storage types:
//
//   - flags: comma-separated flag names → []string
//   - strings → string; bytes → hex ("de ad", "0xdead") → []byte
//   - bool: true/false, 1/0, on/off, yes/no
//   - datetime: RFC 3339 → time.Time
//   - decimal/float: exact decimal or fraction → *big.Rat
//   - enum: value name or integer → int64
//   - other integers → int64 (or uint64 above the int64 range); 0x… accepted
func parseValue(vt *moddefv1.ValueType, st moddefv1.StorageType, text string, enums enumIndex) (any, error) {
	s := strings.TrimSpace(text)

	if fl := vt.GetFlags(); fl != nil {
		known := map[string]bool{}
		for _, name := range fl.GetBits() {
			known[name] = true
		}
		var out []string
		for _, f := range strings.Split(s, ",") {
			f = strings.TrimSpace(f)
			if f == "" {
				continue
			}
			if !known[f] {
				return nil, fmt.Errorf("unknown flag %q", f)
			}
			out = append(out, f)
		}
		return out, nil
	}

	prim := vt.GetPrimitive()
	switch {
	case st == moddefv1.StorageType_STRING_ASCII || st == moddefv1.StorageType_STRING_UTF8 || prim == moddefv1.PrimitiveType_STRING:
		return text, nil
	case st == moddefv1.StorageType_BYTES_RAW || prim == moddefv1.PrimitiveType_BYTES:
		h := strings.NewReplacer(" ", "", ":", "", "-", "").Replace(strings.TrimPrefix(strings.ToLower(s), "0x"))
		b, err := hex.DecodeString(h)
		if err != nil {
			return nil, fmt.Errorf("%q is not hex bytes", text)
		}
		return b, nil
	}

	if s == "" {
		return nil, fmt.Errorf("value is empty")
	}

	if et := vt.GetEnumRef(); et != nil {
		for _, v := range enums[et.GetTypeId()].GetValues() {
			if strings.EqualFold(v.GetName(), s) {
				return v.GetValue(), nil
			}
		}
		iv, err := strconv.ParseInt(s, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a %s value", text, et.GetTypeId())
		}
		return iv, nil
	}

	switch prim {
	case moddefv1.PrimitiveType_BOOL:
		switch strings.ToLower(s) {
		case "true", "1", "on", "yes":
			return true, nil
		case "false", "0", "off", "no":
			return false, nil
		}
		return nil, fmt.Errorf("%q is not a boolean (true/false)", text)
	case moddefv1.PrimitiveType_DATETIME:
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, fmt.Errorf("%q is not an RFC 3339 time (2006-01-02T15:04:05Z)", text)
		}
		return t, nil
	case moddefv1.PrimitiveType_DECIMAL, moddefv1.PrimitiveType_FLOAT32, moddefv1.PrimitiveType_FLOAT64:
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			return nil, fmt.Errorf("%q is not a number", text)
		}
		return r, nil
	}

	// Float storage with an integer (or unset) primitive still takes decimals.
	if st == moddefv1.StorageType_IEEE754_F32 || st == moddefv1.StorageType_IEEE754_F64 {
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			return nil, fmt.Errorf("%q is not a number", text)
		}
		return r, nil
	}
	if iv, err := strconv.ParseInt(s, 0, 64); err == nil {
		return iv, nil
	}
	if uv, err := strconv.ParseUint(s, 0, 64); err == nil {
		return uv, nil
	}
	return nil, fmt.Errorf("%q is not an integer", text)
}
