// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.RuptelaProtocolEncoder@45ae7321
// (modifications: missing data/server attributes are rejected instead of
// encoding "null"; content is bounded by the 2-byte length field).

package ruptela

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// ErrMissingData is returned when a command lacks a required attribute.
var ErrMissingData = errors.New("ruptela: command requires data")

// maxContent keeps 1 + content within the 2-byte length field.
const maxContent = 0xffff - 1

var hexData = regexp.MustCompile(`^(?:[0-9a-fA-F]{2})+$`)

// encodeContent is RuptelaProtocolEncoder.encodeContent: length, 100+type,
// content and CRC-16/KERMIT over type+content (big-endian).
func encodeContent(typ int, content []byte) []byte {
	b := make([]byte, 0, len(content)+5)
	n := 1 + len(content)
	b = append(b, byte(n>>8), byte(n), byte(100+typ))
	b = append(b, content...)
	crc := checksum.CRC16Kermit.Sum16(b[2:])
	return append(b, byte(crc>>8), byte(crc))
}

func be32(v int32) []byte {
	return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

// Encode implements protocol.Adapter (RuptelaProtocolEncoder.encodeCommand).
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	out, err := encode(cmd)
	if err != nil {
		return nil, err
	}
	if len(out) > maxContent+5 {
		return nil, fmt.Errorf("%w: ruptela command too long", protocol.ErrFrameTooLarge)
	}
	return out, nil
}

func encode(cmd protocol.Command) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandCustom:
		data, ok := attrString(cmd, protocol.CommandKeyData)
		if !ok {
			return nil, ErrMissingData
		}
		if len(data) > 2*(maxContent+5) {
			return nil, fmt.Errorf("%w: ruptela command too long", protocol.ErrFrameTooLarge)
		}
		if hexData.MatchString(data) {
			return binary.ParseHex(data) // raw packet, sent as is
		}
		return content(msgSMSViaGPRS, asciiBytes(data))
	case protocol.CommandEngineStop:
		return content(msgSMSViaGPRS, []byte("pass immobilizer 10"))
	case protocol.CommandEngineResume:
		return content(msgSMSViaGPRS, []byte("pass resetimmob"))
	case protocol.CommandRequestPhoto:
		c := []byte{1, 0} // sub-command, source
		c = append(c, be32(0)...)
		c = append(c, be32(math.MaxInt32)...)
		return content(msgFiles, c)
	case protocol.CommandConfiguration:
		data, ok := attrString(cmd, protocol.CommandKeyData)
		if !ok {
			return nil, ErrMissingData
		}
		return content(msgDeviceConfiguration, asciiBytes(data+"\r\n"))
	case protocol.CommandGetVersion:
		return content(msgDeviceVersion, nil)
	case protocol.CommandFirmwareUpdate:
		return content(msgFirmwareUpdate, []byte("|FU_STRT*\r\n"))
	case protocol.CommandOutputControl:
		index, err := attrInt(cmd, protocol.CommandKeyIndex)
		if err != nil {
			return nil, err
		}
		data, err := attrInt(cmd, protocol.CommandKeyData)
		if err != nil {
			return nil, err
		}
		return content(msgSetIO, append(be32(index), be32(data)...))
	case protocol.CommandSetConnection:
		server, ok := attrString(cmd, protocol.CommandKeyServer)
		if !ok {
			return nil, ErrMissingData
		}
		port, err := attrInt(cmd, protocol.CommandKeyPort)
		if err != nil {
			return nil, err
		}
		return content(msgSetConnection, asciiBytes(server+","+strconv.Itoa(int(port))+",TCP"))
	case protocol.CommandSetOdometer:
		v, err := attrInt(cmd, protocol.CommandKeyData)
		if err != nil {
			return nil, err
		}
		return content(msgSetOdometer, be32(v))
	}
	return nil, protocol.ErrUnsupportedCommand
}

func content(typ int, c []byte) ([]byte, error) {
	if len(c) > maxContent {
		return nil, fmt.Errorf("%w: ruptela command too long", protocol.ErrFrameTooLarge)
	}
	return encodeContent(typ, c), nil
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
func attrInt(cmd protocol.Command, key string) (int32, error) {
	v, ok := cmd.Attributes[key]
	if !ok || v == nil {
		return 0, nil
	}
	switch x := v.(type) {
	case int:
		return int32(x), nil
	case int64:
		return int32(x), nil
	case float64:
		return int32(x), nil
	case string:
		n, err := strconv.ParseInt(x, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("%w: ruptela attribute %s is not an integer", protocol.ErrUnsupportedCommand, key)
		}
		return int32(n), nil
	}
	return 0, fmt.Errorf("%w: ruptela attribute %s is not an integer", protocol.ErrUnsupportedCommand, key)
}
