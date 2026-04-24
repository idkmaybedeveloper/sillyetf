package sillyetf

import (
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeScalars(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   []byte
		want any
	}{
		{
			name: "small int",
			in:   []byte{versionMagic, tagSmallInteger, 42},
			want: int64(42),
		},
		{
			name: "int32",
			in:   []byte{versionMagic, tagInteger, 0xff, 0xff, 0xff, 0xfe}, // -2
			want: int64(-2),
		},
		{
			name: "atom true",
			in:   []byte{versionMagic, tagSmallAtom, 4, 't', 'r', 'u', 'e'},
			want: true,
		},
		{
			name: "binary string",
			in:   []byte{versionMagic, tagBinary, 0, 0, 0, 2, 'o', 'k'},
			want: "ok",
		},
		{
			name: "nil list",
			in:   []byte{versionMagic, tagNil},
			want: []any{},
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Decode(tc.in)
			if err != nil {
				t.Fatalf("Decode() error = %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Decode() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestDecodeRejectsTrailingBytes(t *testing.T) {
	t.Parallel()
	_, err := Decode([]byte{versionMagic, tagSmallInteger, 1, 0x99})
	if err == nil {
		t.Fatal("expected trailing bytes error, got nil")
	}
	if !strings.Contains(err.Error(), "trailing bytes") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDecodeRejectsImproperListTail(t *testing.T) {
	t.Parallel()
	// [1 | 2] (improper list): list len=1, elem=1, tail=small_int 2.
	_, err := Decode([]byte{versionMagic, tagList, 0, 0, 0, 1, tagSmallInteger, 1, tagSmallInteger, 2})
	if err == nil {
		t.Fatal("expected improper list error, got nil")
	}
	if !strings.Contains(err.Error(), "improper list tail") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	t.Parallel()

	in := map[string]any{
		"op": int64(0),
		"d": map[string]any{
			"session_id": "abc",
			"ok":         true,
			"list":       []any{int64(1), "x", nil},
		},
	}

	raw, err := Encode(in)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	got, err := Decode(raw)
	if err != nil {
		t.Fatalf("Decode(Encode(..)) error = %v", err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("round-trip mismatch:\n got: %#v\nwant: %#v", got, in)
	}
}

func TestEncodeFloat64SafeIntegerBoundary(t *testing.T) {
	t.Parallel()

	const maxSafe = float64(1<<53 - 1)

	cases := []struct {
		name    string
		in      float64
		wantTag byte
	}{
		{name: "safe int -> integer", in: maxSafe, wantTag: tagSmallBig},
		{name: "unsafe int -> float", in: maxSafe + 1, wantTag: tagNewFloat},
		{name: "fractional -> float", in: 12.5, wantTag: tagNewFloat},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw, err := Encode(tc.in)
			if err != nil {
				t.Fatalf("Encode() error = %v", err)
			}
			if len(raw) < 2 {
				t.Fatalf("Encode() returned too short payload: %v", raw)
			}
			if got := raw[1]; got != tc.wantTag {
				t.Fatalf("first tag = 0x%02x, want 0x%02x", got, tc.wantTag)
			}
		})
	}
}

func TestBigIntRoundTrip(t *testing.T) {
	t.Parallel()

	z := new(big.Int).Lsh(big.NewInt(1), 70) // > int64
	z.Add(z, big.NewInt(12345))
	raw, err := Encode(z)
	if err != nil {
		t.Fatalf("Encode(big.Int) error = %v", err)
	}
	got, err := Decode(raw)
	if err != nil {
		t.Fatalf("Decode(big.Int payload) error = %v", err)
	}
	gotBig, ok := got.(*big.Int)
	if !ok {
		t.Fatalf("decoded value type = %T, want *big.Int", got)
	}
	if gotBig.Cmp(z) != 0 {
		t.Fatalf("decoded big.Int = %s, want %s", gotBig.String(), z.String())
	}
}

func TestJSONBridge(t *testing.T) {
	t.Parallel()

	in := []byte(`{"op":1,"d":{"text":"hi","ok":true}}`)
	etf, err := EncodeJSON(in)
	if err != nil {
		t.Fatalf("EncodeJSON() error = %v", err)
	}
	out, err := DecodeToJSON(etf)
	if err != nil {
		t.Fatalf("DecodeToJSON() error = %v", err)
	}

	var got map[string]any
	var want map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("json.Unmarshal(out) error = %v", err)
	}
	if err := json.Unmarshal(in, &want); err != nil {
		t.Fatalf("json.Unmarshal(in) error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("json bridge mismatch:\n got: %#v\nwant: %#v", got, want)
	}
}

func TestEncodeNaNInf(t *testing.T) {
	t.Parallel()
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		raw, err := Encode(f)
		if err != nil {
			t.Fatalf("Encode(%v) error = %v", f, err)
		}
		if raw[1] != tagNewFloat {
			t.Fatalf("Encode(%v) tag = 0x%02x, want NEW_FLOAT_EXT", f, raw[1])
		}
	}
}
