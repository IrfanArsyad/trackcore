package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.JsonFrameDecoder@45ae7321.
// Minimal jakarta.json (JsonObject) accessors used by the JSON based group C
// decoders, plus JsonFrameDecoder framing. Ported semantics from Traccar
// v6.17.0 (Apache-2.0) org.traccar.protocol.JsonFrameDecoder @45ae7321 and the
// jakarta.json API contract: getString/getInt/getJsonNumber throw for a
// missing key (NullPointerException) or a value of another type
// (ClassCastException); here both are returned as errors.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"

	"trackcore/internal/protocol"
)

// ErrJSON reports a JSON value upstream would fail to read.
var ErrJSON = errors.New("groupc: json")

// JObj is a decoded JSON object (numbers kept as json.Number).
type JObj map[string]any

// ParseJSONObject is Json.createReader(...).readObject(): exactly one JSON
// object with nothing but whitespace after it.
func ParseJSONObject(b []byte) (JObj, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrJSON, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("%w: expected EOF", ErrJSON)
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: not an object", ErrJSON)
	}
	return JObj(o), nil
}

// Has is JsonObject.containsKey.
func (o JObj) Has(k string) bool {
	_, ok := o[k]
	return ok
}

func (o JObj) get(k string) (any, error) {
	v, ok := o[k]
	if !ok || v == nil {
		return nil, fmt.Errorf("%w: missing %q", ErrJSON, k)
	}
	return v, nil
}

// String is JsonObject.getString(k).
func (o JObj) String(k string) (string, error) {
	v, err := o.get(k)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%w: %q is not a string", ErrJSON, k)
	}
	return s, nil
}

// Number is JsonObject.getJsonNumber(k).
func (o JObj) Number(k string) (json.Number, error) {
	v, err := o.get(k)
	if err != nil {
		return "", err
	}
	n, ok := v.(json.Number)
	if !ok {
		return "", fmt.Errorf("%w: %q is not a number", ErrJSON, k)
	}
	return n, nil
}

// Int is JsonObject.getInt(k) (JsonNumber.intValue: truncation, low 32 bits).
func (o JObj) Int(k string) (int, error) {
	n, err := o.Long(k)
	return int(int32(n)), err
}

// Long is JsonNumber.longValue() of key k (truncation, low 64 bits).
func (o JObj) Long(k string) (int64, error) {
	n, err := o.Number(k)
	if err != nil {
		return 0, err
	}
	return NumberLong(n)
}

// NumberLong is JsonNumber.longValue (BigDecimal.longValue semantics).
func NumberLong(n json.Number) (int64, error) {
	if i, err := n.Int64(); err == nil {
		return i, nil
	}
	f, _, err := big.ParseFloat(string(n), 10, 256, big.ToZero)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrJSON, err)
	}
	i, _ := f.Int(nil)
	return int64(i.Uint64()), nil // low 64 bits, like BigInteger.longValue
}

// Double is JsonNumber.doubleValue() of key k.
func (o JObj) Double(k string) (float64, error) {
	n, err := o.Number(k)
	if err != nil {
		return 0, err
	}
	f, err := n.Float64()
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return f, nil // range: Java yields +-Infinity
		}
		return 0, fmt.Errorf("%w: %v", ErrJSON, err)
	}
	return f, nil
}

// Object is JsonObject.getJsonObject(k).
func (o JObj) Object(k string) (JObj, error) {
	v, err := o.get(k)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: %q is not an object", ErrJSON, k)
	}
	return JObj(m), nil
}

// Array is JsonObject.getJsonArray(k).
func (o JObj) Array(k string) ([]any, error) {
	v, err := o.get(k)
	if err != nil {
		return nil, err
	}
	a, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: %q is not an array", ErrJSON, k)
	}
	return a, nil
}

// AsObject is JsonValue.asJsonObject().
func AsObject(v any) (JObj, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: value is not an object", ErrJSON)
	}
	return JObj(m), nil
}

// FrameJSON is JsonFrameDecoder: bytes before the first '{' are skipped and
// the frame ends where the brace nesting returns to zero (braces inside
// strings are counted too, like upstream).
func FrameJSON(buf []byte, max int) (int, error) {
	start := bytes.IndexByte(buf, '{')
	if start < 0 {
		return 0, protocol.ErrNeedMore // upstream keeps the bytes (bounded by MaxFrame)
	}
	if start > 0 {
		return 0, protocol.Skip(start)
	}
	nesting := 1
	for i := 1; i < len(buf); i++ {
		switch buf[i] {
		case '{':
			nesting++
		case '}':
			nesting--
			if nesting == 0 {
				if i+1 > max {
					return 0, protocol.ErrFrameTooLarge
				}
				return i + 1, nil
			}
		}
	}
	return 0, protocol.ErrNeedMore
}

// JSONErr wraps a JSON access failure as an invalid frame.
func JSONErr(err error) error { return fmt.Errorf("%w: %v", protocol.ErrInvalidFrame, err) }
