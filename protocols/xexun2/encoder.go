package xexun2

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Xexun2ProtocolEncoder@45ae7321
// and org.traccar.protocol.Xexun2FrameEncoder@45ae7321. Modifications: Encode
// returns the escaped wire bytes (protocol encoder + frame encoder); command
// text longer than the 10-bit payload length (1023 bytes) is rejected.

import (
	"fmt"
	"math"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// escape is Xexun2FrameEncoder.encode: the first and last two bytes (flags)
// are copied, 0xFAAF/0xFBBF pairs in between become 0xFBBF01/0xFBBF02.
func escape(msg []byte) []byte {
	if len(msg) < 4 {
		return append([]byte(nil), msg...)
	}
	out := make([]byte, 0, len(msg)+len(msg)/2+4)
	out = append(out, msg[:2]...)
	i := 2
	for len(msg)-i > 2 {
		b := msg[i]
		i++
		switch {
		case b == 0xfa && msg[i] == 0xaf:
			i++
			out = append(out, 0xfb, 0xbf, 0x01)
		case b == 0xfb && msg[i] == 0xbf:
			i++
			out = append(out, 0xfb, 0xbf, 0x02)
		default:
			out = append(out, b)
		}
	}
	// upstream readBytes(2): the remainder is always 2 bytes for frames that
	// end in the 0xFAAF flag; a shorter tail is copied as is.
	return append(out, msg[i:]...)
}

// asciiBytes is String.getBytes(US_ASCII): non-ASCII runes become '?'.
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

// encodeContent is Xexun2ProtocolEncoder.encodeContent followed by the frame
// encoder.
func encodeContent(uniqueID, content string) ([]byte, error) {
	message := asciiBytes(content)
	if len(message) > maxContent {
		return nil, fmt.Errorf("%w: xexun2 command longer than %d bytes", protocol.ErrFrameTooLarge, maxContent)
	}
	imei, err := binary.ParseHex(uniqueID + "0")
	if err != nil || len(uniqueID) == 0 {
		return nil, fmt.Errorf("%w: xexun2 unique id %q is not a hex IMEI", protocol.ErrInvalidFrame, uniqueID)
	}
	if len(imei) > 16 {
		return nil, fmt.Errorf("%w: xexun2 unique id too long", protocol.ErrInvalidFrame)
	}
	w := binary.NewWriter(16 + len(imei) + len(message))
	w.U16(flagValue)
	w.U16(msgCommand)
	w.U16(1) // index
	w.Write(imei)
	w.U16(uint16(len(message)))
	w.U16(checksum.IP(message))
	w.Write(message)
	w.U16(flagValue)
	raw, err := w.Result()
	if err != nil {
		return nil, err
	}
	return escape(raw), nil
}

// intAttr is Command.getInteger (ExtendedModel.parseAsInteger): numbers are
// truncated, strings parsed, anything else is 0.
func intAttr(cmd protocol.Command, key string) (int, error) {
	switch v := cmd.Attributes[key].(type) {
	case nil:
		return 0, nil
	case int:
		return v, nil
	case int64:
		return int(int32(v)), nil
	case float64:
		if math.IsNaN(v) {
			return 0, nil
		}
		return int(int32(math.Max(math.MinInt32, math.Min(math.MaxInt32, math.Trunc(v))))), nil
	case string:
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("%w: xexun2 attribute %s is not an integer", protocol.ErrInvalidFrame, key)
		}
		return int(n), nil
	case bool:
		return 0, nil
	}
	return 0, nil
}

func encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	uniqueID := ""
	if s != nil {
		uniqueID = s.UniqueID // upstream getUniqueId(command.getDeviceId())
	}
	switch cmd.Type {
	case protocol.CommandCustom:
		data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
		if !ok {
			return nil, fmt.Errorf("%w: xexun2 custom command requires attribute data", protocol.ErrInvalidFrame)
		}
		return encodeContent(uniqueID, data)
	case protocol.CommandPositionPeriodic:
		f, err := intAttr(cmd, protocol.CommandKeyFrequency)
		if err != nil {
			return nil, err
		}
		return encodeContent(uniqueID, fmt.Sprintf("tracking_send=%d,%d", f, f))
	case protocol.CommandPowerOff:
		return encodeContent(uniqueID, "of=1")
	case protocol.CommandRebootDevice:
		return encodeContent(uniqueID, "reset")
	}
	return nil, fmt.Errorf("%w: xexun2 %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
