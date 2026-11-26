// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.GalileoProtocolEncoder@45ae7321
// (modification: command text longer than 255 bytes is rejected instead of
// writing a truncated one-byte length; missing data is an error).

package galileo

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// ErrMissingData is returned when a command lacks its data attribute.
var ErrMissingData = errors.New("galileo: command requires data")

// maxText is the one-byte command text length bound (tag 0xE1).
const maxText = 255

// Encode implements protocol.Adapter (GalileoProtocolEncoder.encodeCommand).
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandCustom, protocol.CommandOutputControl:
	default:
		return nil, protocol.ErrUnsupportedCommand
	}
	uid := ""
	if s != nil {
		uid = s.UniqueID
	}
	if uid == "" {
		return nil, protocol.ErrNotIdentified
	}
	data, ok := attrString(cmd, protocol.CommandKeyData)
	if !ok {
		return nil, ErrMissingData
	}
	text := data
	if cmd.Type == protocol.CommandOutputControl {
		index, err := attrInt(cmd, protocol.CommandKeyIndex)
		if err != nil {
			return nil, err
		}
		text = "Out " + strconv.Itoa(index) + "," + data
	}
	return encodeText(uid, text)
}

// encodeText is GalileoProtocolEncoder.encodeText.
func encodeText(uniqueID, text string) ([]byte, error) {
	id := asciiBytes(uniqueID)
	t := asciiBytes(text)
	if len(t) > maxText || len(id) > 64 {
		return nil, fmt.Errorf("%w: galileo command text longer than %d bytes", protocol.ErrFrameTooLarge, maxText)
	}
	w := binary.NewWriter(len(id) + len(t) + 16)
	w.U8(0x01)
	w.U16LE(uint16(len(id) + len(t) + 11))
	w.U8(0x03) // imei tag
	w.Write(id)
	w.U8(0x04) // device id tag
	w.U16LE(0) // not needed if imei provided
	w.U8(0xE0) // index tag
	w.U32LE(0) // index
	w.U8(0xE1) // command text tag
	w.U8(uint8(len(t)))
	w.Write(t)
	w.U16LE(checksum.CRC16Modbus.Sum16(w.Bytes()))
	out, err := w.Result()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), out...), nil
}

// asciiBytes encodes like Java String.getBytes(US_ASCII): non-ASCII -> '?'.
func asciiBytes(s string) []byte {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r < 0x80 {
			b = append(b, byte(r))
		} else {
			b = append(b, '?')
		}
	}
	return b
}

// attrString mirrors ExtendedModel.getString (value.toString()).
func attrString(cmd protocol.Command, key string) (string, bool) {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return "", false
	}
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatFloat(x, 'f', 1, 64), true // Java Double.toString
		}
		return strconv.FormatFloat(x, 'g', -1, 64), true
	}
	return fmt.Sprint(v), true
}

// attrInt mirrors ExtendedModel.getInteger (Number.intValue or
// Integer.parseInt; missing = 0).
func attrInt(cmd protocol.Command, key string) (int, error) {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return 0, nil
	}
	switch x := v.(type) {
	case int:
		return int(int32(x)), nil
	case int64:
		return int(int32(x)), nil
	case float64:
		return int(int32(x)), nil
	case string:
		n, err := strconv.ParseInt(x, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("%w: galileo attribute %s is not an integer", protocol.ErrUnsupportedCommand, key)
		}
		return int(n), nil
	}
	return 0, fmt.Errorf("%w: galileo attribute %s is not an integer", protocol.ErrUnsupportedCommand, key)
}
