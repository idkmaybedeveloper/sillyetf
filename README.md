# sillyetf

tiny go lib for encoding/decoding Erlang External Term Format (etf), aimed at
discord gateway traffic (`encoding=etf`).

if you've ever stared at binary ws frames and wondered where your nice json
object went, this is for that

## why this exists

discord gateway commonly runs with:

- `encoding=etf`
- `compress=zstd-stream`

so the real pipeline is:

`tls -> ws -> zstd stream -> etf term -> event map`

`sillyetf` handles only the etf part. it does **not** do ws or zstd...

## features

- `Decode([]byte)` for one etf term with strict validation:
  - requires version byte `131`
  - errors on trailing bytes
  - rejects improper list tails (`LIST_EXT` must terminate with `NIL_EXT`)
- `Encode(any)` from Go values to etf
- json bridge helpers:
  - `EncodeJSON([]byte)`
  - `DecodeToJSON([]byte)`
- `*big.Int` support via `SMALL_BIG_EXT` / `LARGE_BIG_EXT`

## supported etf tags

- `NEW_FLOAT_EXT` (70)
- `SMALL_INTEGER_EXT` (97)
- `INTEGER_EXT` (98)
- `ATOM_EXT` (100) / `SMALL_ATOM_EXT` (115)
- `SMALL_TUPLE_EXT` (104) / `LARGE_TUPLE_EXT` (105)
- `NIL_EXT` (106)
- `STRING_EXT` (107)
- `LIST_EXT` (108)
- `BINARY_EXT` (109)
- `SMALL_BIG_EXT` (110) / `LARGE_BIG_EXT` (111)
- `MAP_EXT` (116)
- `ATOM_UTF8_EXT` (118) / `SMALL_ATOM_UTF8_EXT` (119)

## value mapping

decode result mappings:

- map -> `map[string]any`
- list/tuple -> `[]any`
- binary/string -> `string`
- atoms `true` / `false` -> `bool`
- atoms `nil` / `null` / `undefined` -> `nil`
- int tags -> `int64`
- big int tags -> `int64` when fits, otherwise `*big.Int`

encode input mappings:

- `nil` -> atom `"nil"`
- `bool` -> atoms `"true"`/`"false"`
- `string`, `[]byte` -> `BINARY_EXT`
- integer types -> integer tags / big-int tags
- `float64`:
  - whole number in js-safe range `[-(2^53-1), 2^53-1]` -> integer tags
  - otherwise -> `NEW_FLOAT_EXT`
- slices -> proper list (`LIST_EXT` + `NIL_EXT`)
- `map[string]any` -> `MAP_EXT`

## zstd-stream note (important)

discord uses **stream** compression, not "one compressed blob per message". that
means you keep one long-lived zstd decoder for the socket lifetime and feed
incoming bytes into it continuously. then you pass decompressed chunks into etf
decode boundaries in your gateway layer

this package intentionally does not solve framing/compression state

## quick usage

```go
payload := map[string]any{
    "op": int64(1),
    "d":  map[string]any{"heartbeat": true},
}

raw, err := sillyetf.Encode(payload)
if err != nil {
    panic(err)
}

decoded, err := sillyetf.Decode(raw)
if err != nil {
    panic(err)
}
_ = decoded
```

## run tests

```bash
go test -v ./...
```
