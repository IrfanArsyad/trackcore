package groupc

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.StringProtocolEncoder@45ae7321.
// Command formatting helpers mirroring upstream StringProtocolEncoder
// .formatCommand and Java value-to-string conversion (Traccar v6.17.0,
// Apache-2.0, org.traccar.StringProtocolEncoder @45ae7321).

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
)

// UniqueID returns the device unique id for commands (getUniqueId): the
// session identity, else a uniqueId command attribute.
func UniqueID(cmd protocol.Command, s *protocol.Session) (string, error) {
	if s != nil && s.UniqueID != "" {
		return s.UniqueID, nil
	}
	if v := cmd.String(protocol.CommandKeyUniqueID); v != "" {
		return v, nil
	}
	return "", protocol.ErrNotIdentified
}

// ValueFormatter is StringProtocolEncoder.ValueFormatter: it returns the
// formatted value and true, or false to fall back to the default.
type ValueFormatter func(key string, value any, present bool) (string, bool)

// Format is formatCommand(command, format, formatter, keys...): every key is
// replaced by the device unique id (Command.KEY_UNIQUE_ID), the formatter
// output, the attribute's Java toString() or "". format uses only %s verbs.
func Format(cmd protocol.Command, s *protocol.Session, format string, vf ValueFormatter, keys ...string) (string, error) {
	values := make([]any, len(keys))
	for i, k := range keys {
		if k == protocol.CommandKeyUniqueID {
			id, err := UniqueID(cmd, s)
			if err != nil {
				return "", err
			}
			values[i] = id
			continue
		}
		v, ok := cmd.Attributes[k]
		if ok && v == nil {
			ok = false
		}
		value := ""
		done := false
		if vf != nil {
			value, done = vf(k, v, ok)
		}
		if !done && ok {
			value = JavaString(v)
		}
		values[i] = value
	}
	return fmt.Sprintf(format, values...), nil
}

// JavaString renders an attribute value like Java Object.toString() for the
// types Jackson produces (String, Integer/Long, Double, Boolean). Integral
// float64 values (JSON numbers decoded without type information) render as
// integers, matching Jackson's Integer/Long for integral literals.
func JavaString(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x)
	case json.Number:
		return x.String()
	case float32:
		return JavaDouble(float64(x))
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return JavaDouble(x)
	}
	return fmt.Sprint(v)
}

// JavaDouble is Double.toString(d).
func JavaDouble(d float64) string {
	switch {
	case math.IsNaN(d):
		return "NaN"
	case math.IsInf(d, 1):
		return "Infinity"
	case math.IsInf(d, -1):
		return "-Infinity"
	case d == 0:
		if math.Signbit(d) {
			return "-0.0"
		}
		return "0.0"
	}
	a := math.Abs(d)
	if a >= 1e-3 && a < 1e7 {
		s := strconv.FormatFloat(d, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(d, 'E', -1, 64) // e.g. 1E+07, 1.5E-04
	mant, exp, _ := strings.Cut(s, "E")
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	e, _ := strconv.Atoi(exp)
	return mant + "E" + strconv.Itoa(e)
}

// Number returns a numeric attribute as int64 ((Number) value).longValue()).
func Number(cmd protocol.Command, key string) (int64, bool) {
	return NumberValue(cmd.Attributes[key])
}

// NumberValue converts a numeric attribute (long value, truncating).
func NumberValue(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint8:
		return int64(x), true
	case uint16:
		return int64(x), true
	case uint32:
		return int64(x), true
	case uint64:
		return int64(x), true
	case float32:
		return int64(x), true
	case float64:
		if math.IsNaN(x) {
			return 0, true
		}
		return int64(x), true
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, true
		}
		if f, err := x.Float64(); err == nil {
			return int64(f), true
		}
	}
	return 0, false
}

// Bool returns a boolean attribute (Command.getBoolean: missing = false).
func Bool(cmd protocol.Command, key string) bool {
	switch x := cmd.Attributes[key].(type) {
	case bool:
		return x
	case string:
		return x == "true"
	}
	return false
}

// Int returns a numeric attribute as int (Command.getInteger: missing = 0).
func Int(cmd protocol.Command, key string) int {
	v, _ := Number(cmd, key)
	return int(v)
}

// Unsupported is the encode error for unsupported command types.
func Unsupported(cmd protocol.Command) error {
	return fmt.Errorf("%w: %s", protocol.ErrUnsupportedCommand, cmd.Type)
}
