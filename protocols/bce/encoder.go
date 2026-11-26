package bce

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.BceProtocolEncoder@45ae7321.
//
// Material modifications: a non-numeric device unique id or data value
// returns an error instead of throwing NumberFormatException.

import (
	"fmt"
	"math"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// Encode implements protocol.Adapter. Only outputControl is supported
// (BceProtocol.setSupportedDataCommands).
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	if cmd.Type != protocol.CommandOutputControl {
		return nil, protocol.ErrUnsupportedCommand
	}
	if s == nil || s.UniqueID == "" {
		return nil, protocol.ErrNotIdentified
	}
	imei, err := strconv.ParseInt(s.UniqueID, 10, 64) // Long.parseLong
	if err != nil {
		return nil, fmt.Errorf("%w: unique id %q is not numeric", protocol.ErrUnsupportedCommand, s.UniqueID)
	}
	index, err := attrInt(cmd.Attributes[protocol.CommandKeyIndex])
	if err != nil {
		return nil, fmt.Errorf("%w: index: %v", protocol.ErrUnsupportedCommand, err)
	}
	data, ok := attrString(cmd.Attributes[protocol.CommandKeyData])
	if !ok {
		return nil, fmt.Errorf("%w: data required", protocol.ErrUnsupportedCommand)
	}
	value, err := strconv.ParseInt(data, 10, 32) // Integer.parseInt
	if err != nil {
		return nil, fmt.Errorf("%w: data %q is not an integer", protocol.ErrUnsupportedCommand, data)
	}

	w := binary.NewWriter(32)
	w.U64LE(uint64(imei))
	w.U16LE(1 + 1 + 3 + 1) // length
	w.U8(msgOutputControl)
	if index == 1 {
		w.U8(0x0a)
	} else {
		w.U8(0x0b)
	}
	w.U8(0xff) // index
	w.U8(0x00) // form id
	if value > 0 {
		w.U16LE(0x0055)
	} else {
		w.U16LE(0x0000)
	}
	w.U8(sum8(w.Bytes()))
	return w.Result()
}

// attrInt is ExtendedModel.getInteger (missing = 0, numbers truncated,
// strings parsed with Integer.parseInt).
func attrInt(v any) (int, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int:
		return int(int32(x)), nil
	case int64:
		return int(int32(x)), nil
	case int32:
		return int(x), nil
	case float64:
		if math.IsNaN(x) {
			return 0, nil
		}
		return int(int32(math.Max(math.MinInt32, math.Min(math.MaxInt32, math.Trunc(x))))), nil
	case bool:
		return 0, fmt.Errorf("not a number: %v", x)
	case string:
		n, err := strconv.ParseInt(x, 10, 32)
		if err != nil {
			return 0, err
		}
		return int(n), nil
	default:
		return 0, fmt.Errorf("unsupported value %T", v)
	}
}

// attrString is ExtendedModel.getString (value.toString()).
func attrString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatFloat(x, 'f', 1, 64), true // Double.toString
		}
		return strconv.FormatFloat(x, 'g', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	default:
		return fmt.Sprint(x), true
	}
}
