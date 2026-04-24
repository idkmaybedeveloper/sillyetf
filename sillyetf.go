// Package sillyetf implements a minimal subset of the Erlang External Term Format
// (https://www.erlang.org/doc/apps/erts/erl_ext_dist.html) sufficient to
// interoperate with discords gateway `encoding=etf` transport
//
// supported types:
//
//	VERSION_MAGIC (131)          - header
//	NEW_FLOAT_EXT (70)           - 64-bit IEEE float
//	SMALL_INTEGER_EXT (97)       - uint8
//	INTEGER_EXT (98)             - int32
//	SMALL_TUPLE_EXT (104)        - decode only (unlikely from discord)
//	NIL_EXT (106)                - []
//	STRING_EXT (107)             - []byte-as-string
//	LIST_EXT (108)               - [...]
//	BINARY_EXT (109)             - string / bytes
//	SMALL_BIG_EXT (110)          - big int
//	LARGE_BIG_EXT (111)          - big int
//	MAP_EXT (116)                - map
//	ATOM_UTF8_EXT (118)          - atom
//	SMALL_ATOM_UTF8_EXT (119)    - atom (true/false/nil -> bool/nil)
//	ATOM_EXT (100)               - legacy atom
//	SMALL_ATOM_EXT (115)         - legacy atom
package sillyetf

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
)

const versionMagic = 131

const (
	tagNewFloat      = 70
	tagSmallInteger  = 97
	tagInteger       = 98
	tagAtom          = 100
	tagSmallTuple    = 104
	tagLargeTuple    = 105
	tagNil           = 106
	tagString        = 107
	tagList          = 108
	tagBinary        = 109
	tagSmallBig      = 110
	tagLargeBig      = 111
	tagSmallAtom     = 115
	tagMap           = 116
	tagAtomUTF8      = 118
	tagSmallAtomUTF8 = 119
)

// Decode parses a single etf term starting with the 131 version magic and
// returns it as a go any tree using these conversions:
//
//	map_ext        		   -> map[string]any   (non-string keys are stringified)
//	list_ext       		   -> []any
//	binary/string  		   -> string
//	atom true/false/nil    -> bool / nil
//	other atoms            -> string
//	small_integer, integer -> int64
//	small_big, large_big   -> int64 when fits, *big.Int otherwise
//	new_float      		   -> float64
//	tuple          		   -> []any (small/large)
func Decode(b []byte) (any, error) {
	d := &decoder{buf: b}
	if err := d.expectByte(versionMagic); err != nil {
		return nil, err
	}
	v, err := d.term()
	if err != nil {
		return nil, err
	}
	if d.pos != len(d.buf) {
		return nil, fmt.Errorf("etf: trailing bytes after term (%d unread)", len(d.buf)-d.pos)
	}
	return v, nil
}

type decoder struct {
	buf []byte
	pos int
}

func (d *decoder) need(n int) error {
	if d.pos+n > len(d.buf) {
		return fmt.Errorf("etf: unexpected EOF (need %d at %d, have %d)", n, d.pos, len(d.buf))
	}
	return nil
}

func (d *decoder) readByte() (byte, error) {
	if err := d.need(1); err != nil {
		return 0, err
	}
	c := d.buf[d.pos]
	d.pos++
	return c, nil
}

func (d *decoder) readU16() (uint16, error) {
	if err := d.need(2); err != nil {
		return 0, err
	}
	v := binary.BigEndian.Uint16(d.buf[d.pos:])
	d.pos += 2
	return v, nil
}

func (d *decoder) readU32() (uint32, error) {
	if err := d.need(4); err != nil {
		return 0, err
	}
	v := binary.BigEndian.Uint32(d.buf[d.pos:])
	d.pos += 4
	return v, nil
}

func (d *decoder) readI32() (int32, error) {
	u, err := d.readU32()
	return int32(u), err
}

func (d *decoder) readN(n int) ([]byte, error) {
	if err := d.need(n); err != nil {
		return nil, err
	}
	out := d.buf[d.pos : d.pos+n]
	d.pos += n
	return out, nil
}

func (d *decoder) expectByte(b byte) error {
	c, err := d.readByte()
	if err != nil {
		return err
	}
	if c != b {
		return fmt.Errorf("etf: expected byte 0x%02x at %d, got 0x%02x", b, d.pos-1, c)
	}
	return nil
}

func atomToValue(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	case "nil", "null", "undefined":
		return nil
	}
	return s
}

func (d *decoder) term() (any, error) {
	tag, err := d.readByte()
	if err != nil {
		return nil, err
	}
	switch tag {
	case tagNewFloat:
		raw, err := d.readN(8)
		if err != nil {
			return nil, err
		}
		bits := binary.BigEndian.Uint64(raw)
		return math.Float64frombits(bits), nil

	case tagSmallInteger:
		b, err := d.readByte()
		if err != nil {
			return nil, err
		}
		return int64(b), nil

	case tagInteger:
		i, err := d.readI32()
		if err != nil {
			return nil, err
		}
		return int64(i), nil

	case tagAtom, tagAtomUTF8:
		n, err := d.readU16()
		if err != nil {
			return nil, err
		}
		raw, err := d.readN(int(n))
		if err != nil {
			return nil, err
		}
		return atomToValue(string(raw)), nil

	case tagSmallAtom, tagSmallAtomUTF8:
		n, err := d.readByte()
		if err != nil {
			return nil, err
		}
		raw, err := d.readN(int(n))
		if err != nil {
			return nil, err
		}
		return atomToValue(string(raw)), nil

	case tagBinary:
		n, err := d.readU32()
		if err != nil {
			return nil, err
		}
		raw, err := d.readN(int(n))
		if err != nil {
			return nil, err
		}
		return string(raw), nil

	case tagString:
		n, err := d.readU16()
		if err != nil {
			return nil, err
		}
		raw, err := d.readN(int(n))
		if err != nil {
			return nil, err
		}
		return string(raw), nil

	case tagNil:
		return []any{}, nil

	case tagList:
		n, err := d.readU32()
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, n)
		for i := uint32(0); i < n; i++ {
			v, err := d.term()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		// discord gateway payloads use proper lists only, terminated by NIL_EXT
		// reject improper lists explicitly instead of silently discarding tails
		tailTag, err := d.readByte()
		if err != nil {
			return nil, err
		}
		if tailTag != tagNil {
			return nil, fmt.Errorf("etf: improper list tail tag 0x%02x at %d", tailTag, d.pos-1)
		}
		return out, nil

	case tagSmallTuple:
		n, err := d.readByte()
		if err != nil {
			return nil, err
		}
		return d.readTuple(int(n))

	case tagLargeTuple:
		n, err := d.readU32()
		if err != nil {
			return nil, err
		}
		return d.readTuple(int(n))

	case tagMap:
		n, err := d.readU32()
		if err != nil {
			return nil, err
		}
		out := make(map[string]any, n)
		for i := uint32(0); i < n; i++ {
			k, err := d.term()
			if err != nil {
				return nil, err
			}
			v, err := d.term()
			if err != nil {
				return nil, err
			}
			out[toMapKey(k)] = v
		}
		return out, nil

	case tagSmallBig:
		n, err := d.readByte()
		if err != nil {
			return nil, err
		}
		return d.readBig(int(n))

	case tagLargeBig:
		n, err := d.readU32()
		if err != nil {
			return nil, err
		}
		return d.readBig(int(n))

	default:
		return nil, fmt.Errorf("etf: unsupported tag 0x%02x at %d", tag, d.pos-1)
	}
}

func (d *decoder) readTuple(n int) ([]any, error) {
	out := make([]any, n)
	for i := 0; i < n; i++ {
		v, err := d.term()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (d *decoder) readBig(n int) (any, error) {
	sign, err := d.readByte()
	if err != nil {
		return nil, err
	}
	raw, err := d.readN(n)
	if err != nil {
		return nil, err
	}
	/* le unsigned bytes; convert to big-endian for big.Int */
	rev := make([]byte, n)
	for i := 0; i < n; i++ {
		rev[i] = raw[n-1-i]
	}
	z := new(big.Int).SetBytes(rev)
	if sign == 1 {
		z.Neg(z)
	}
	if z.IsInt64() {
		return z.Int64(), nil
	}
	return z, nil
}

func toMapKey(k any) string {
	switch v := k.(type) {
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case int64:
		return fmt.Sprintf("%d", v)
	case float64:
		return fmt.Sprintf("%v", v)
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}

// enc converts a Go value tree (typically obtained from json.Unmarshal) to
// an etf byte stream including the 131 version magic
//
// rules:
// nil              				  -> atom "nil"
// bool             				  -> atom "true"/"false"
// float64 (not whole) 			      -> NEW_FLOAT_EXT
// float64 (whole)                    -> encoded as int
// int, int8...int64, uint8...uint64  -> appropriate integer encoding
// string           				  -> BINARY_EXT
// []byte           				  -> BINARY_EXT
// []any / []T      				  -> LIST_EXT + NIL_EXT tail
// map[string]any   				  -> MAP_EXT
// json.RawMessage  				  -> decoded then re-encoded
// *big.Int         				  -> SMALL/LARGE_BIG_EXT
func Encode(v any) ([]byte, error) {
	e := &encoder{}
	e.buf = append(e.buf, versionMagic)
	if err := e.value(v); err != nil {
		return nil, err
	}
	return e.buf, nil
}

type encoder struct{ buf []byte }

func (e *encoder) writeByte(b byte) { e.buf = append(e.buf, b) }

func (e *encoder) writeU16(v uint16) {
	var tmp [2]byte
	binary.BigEndian.PutUint16(tmp[:], v)
	e.buf = append(e.buf, tmp[:]...)
}

func (e *encoder) writeU32(v uint32) {
	var tmp [4]byte
	binary.BigEndian.PutUint32(tmp[:], v)
	e.buf = append(e.buf, tmp[:]...)
}

func (e *encoder) writeBytes(b []byte) { e.buf = append(e.buf, b...) }

func (e *encoder) value(v any) error {
	const maxSafeJSONInteger = 1<<53 - 1
	if v == nil {
		return e.atom("nil")
	}
	switch x := v.(type) {
	case bool:
		if x {
			return e.atom("true")
		}
		return e.atom("false")

	case string:
		return e.binary([]byte(x))

	case []byte:
		return e.binary(x)

	case float64:
		// json decoder always yields float64 even for integers. prefer an
		// integer encoding when the value has no fractional part and is in
		// js-safe integer range (beyond that float64 may already be rounded).
		if x == math.Floor(x) && !math.IsInf(x, 0) && x >= -maxSafeJSONInteger && x <= maxSafeJSONInteger {
			return e.integer(int64(x))
		}
		return e.newFloat(x)

	case float32:
		return e.newFloat(float64(x))

	case int:
		return e.integer(int64(x))
	case int8:
		return e.integer(int64(x))
	case int16:
		return e.integer(int64(x))
	case int32:
		return e.integer(int64(x))
	case int64:
		return e.integer(x)
	case uint:
		return e.integer(int64(x))
	case uint8:
		return e.integer(int64(x))
	case uint16:
		return e.integer(int64(x))
	case uint32:
		return e.integer(int64(x))
	case uint64:
		if x <= math.MaxInt64 {
			return e.integer(int64(x))
		}
		return e.bigInt(new(big.Int).SetUint64(x))

	case *big.Int:
		return e.bigInt(x)

	case json.RawMessage:
		var decoded any
		if len(x) == 0 {
			decoded = nil
		} else if err := json.Unmarshal(x, &decoded); err != nil {
			return err
		}
		return e.value(decoded)

	case []any:
		return e.list(x)

	case []string:
		tmp := make([]any, len(x))
		for i, s := range x {
			tmp[i] = s
		}
		return e.list(tmp)

	case []int:
		tmp := make([]any, len(x))
		for i, n := range x {
			tmp[i] = int64(n)
		}
		return e.list(tmp)

	case []int64:
		tmp := make([]any, len(x))
		for i, n := range x {
			tmp[i] = n
		}
		return e.list(tmp)

	case []float64:
		tmp := make([]any, len(x))
		for i, n := range x {
			tmp[i] = n
		}
		return e.list(tmp)

	case map[string]any:
		return e.mapping(x)

	case map[string]string:
		tmp := make(map[string]any, len(x))
		for k, v := range x {
			tmp[k] = v
		}
		return e.mapping(tmp)
	}

	// fallback: round-trip through JSON so any custom type (e.g. a struct
	// with json tags) still serializes correctly.
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("etf: cannot encode %T: %w", v, err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("etf: reflection fallback failed for %T: %w", v, err)
	}
	return e.value(decoded)
}

func (e *encoder) atom(s string) error {
	// discords erlpack decoder (cpp/decoder.h) predates the utf-8 atom tags
	// (ATOM_UTF8_EXT=118, SMALL_ATOM_UTF8_EXT=119) and raises "Unsupported
	// erlang term type identifier found" on them. stick to the legacy latin-1
	// tags (ATOM_EXT=100, SMALL_ATOM_EXT=115), which erlpack always supports.
	// our atoms here are ascii-only ("true", "false", "nil") so latin-1 is safe.
	if len(s) > 0xFF {
		e.writeByte(tagAtom)
		e.writeU16(uint16(len(s)))
	} else {
		e.writeByte(tagSmallAtom)
		e.writeByte(byte(len(s)))
	}
	e.writeBytes([]byte(s))
	return nil
}

func (e *encoder) binary(b []byte) error {
	e.writeByte(tagBinary)
	e.writeU32(uint32(len(b)))
	e.writeBytes(b)
	return nil
}

func (e *encoder) integer(v int64) error {
	if v >= 0 && v <= 0xFF {
		e.writeByte(tagSmallInteger)
		e.writeByte(byte(v))
		return nil
	}
	if v >= math.MinInt32 && v <= math.MaxInt32 {
		e.writeByte(tagInteger)
		e.writeU32(uint32(int32(v)))
		return nil
	}
	return e.bigInt(big.NewInt(v))
}

func (e *encoder) bigInt(z *big.Int) error {
	sign := byte(0)
	abs := new(big.Int).Set(z)
	if z.Sign() < 0 {
		sign = 1
		abs.Neg(abs)
	}
	be := abs.Bytes()
	// reverse to le as required by SMALL/LARGE_BIG_EXT.
	le := make([]byte, len(be))
	for i, b := range be {
		le[len(be)-1-i] = b
	}
	if len(le) <= 0xFF {
		e.writeByte(tagSmallBig)
		e.writeByte(byte(len(le)))
	} else {
		e.writeByte(tagLargeBig)
		e.writeU32(uint32(len(le)))
	}
	e.writeByte(sign)
	e.writeBytes(le)
	return nil
}

func (e *encoder) newFloat(f float64) error {
	e.writeByte(tagNewFloat)
	var tmp [8]byte
	binary.BigEndian.PutUint64(tmp[:], math.Float64bits(f))
	e.writeBytes(tmp[:])
	return nil
}

func (e *encoder) list(xs []any) error {
	if len(xs) == 0 {
		e.writeByte(tagNil)
		return nil
	}
	e.writeByte(tagList)
	e.writeU32(uint32(len(xs)))
	for _, v := range xs {
		if err := e.value(v); err != nil {
			return err
		}
	}
	e.writeByte(tagNil) // proper list tail
	return nil
}

func (e *encoder) mapping(m map[string]any) error {
	e.writeByte(tagMap)
	e.writeU32(uint32(len(m)))
	for k, v := range m {
		if err := e.binary([]byte(k)); err != nil {
			return err
		}
		if err := e.value(v); err != nil {
			return err
		}
	}
	return nil
}

// DecodeToJSON decodes etf bytes and returns an equivalent json encoding
// helper for bridging into existing json-based code paths
func DecodeToJSON(b []byte) ([]byte, error) {
	v, err := Decode(b)
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// EncodeJSON parses json and re-encodes the resulting tree as etf
func EncodeJSON(b []byte) ([]byte, error) {
	var v any
	if len(b) == 0 {
		v = nil
	} else if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return Encode(v)
}
