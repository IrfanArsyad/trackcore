package teltonika

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// messageMinimumLength is TeltonikaFrameDecoder.MESSAGE_MINIMUM_LENGTH.
const messageMinimumLength = 12

// frame ports TeltonikaFrameDecoder: a single 0xFF keep-alive byte, an
// identification frame "<u16 len><IMEI>" or an AVL packet
// "<u32 0><u32 dataLength><data><u32 crc>". Declared lengths beyond
// MaxFrame are rejected before buffering.
func frame(buf []byte, s *protocol.Session) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if s != nil && s.Transport == protocol.UDP {
		return len(buf), nil
	}
	if buf[0] == 0xff {
		return 1, nil
	}
	if len(buf) < messageMinimumLength {
		return 0, protocol.ErrNeedMore
	}
	length := int(buf[0])<<8 | int(buf[1])
	var total int
	if length > 0 {
		total = length + 2
	} else {
		dataLength := int32(uint32(buf[4])<<24 | uint32(buf[5])<<16 | uint32(buf[6])<<8 | uint32(buf[7]))
		if dataLength < 0 {
			return 0, fmt.Errorf("%w: negative data length", protocol.ErrInvalidFrame)
		}
		total = int(dataLength) + 12
	}
	if total > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) < total {
		return 0, protocol.ErrNeedMore
	}
	return total, nil
}

var hexData = regexp.MustCompile(`^(?:[0-9a-fA-F]{2})+$`)

// ErrMissingData is returned for custom commands without a data attribute.
var ErrMissingData = errors.New("teltonika: custom command requires data")

// encodeContent builds a codec 12 command packet (TeltonikaProtocolEncoder).
func encodeContent(content []byte) ([]byte, error) {
	if len(content) > MaxFrame-20 {
		return nil, protocol.ErrFrameTooLarge
	}
	w := binary.NewWriter(len(content) + 32)
	w.U32(0)
	w.U32(uint32(len(content) + 8))
	w.U8(Codec12)
	w.U8(1) // quantity
	w.U8(5) // type
	w.U32(uint32(len(content)))
	w.Write(content)
	w.U8(1) // quantity
	b := w.Bytes()
	w.U32(checksum.CRC16IBM.Sum(b[8:]))
	return w.Result()
}

func encode(cmd protocol.Command) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandEngineStop:
		return encodeContent([]byte("setdigout 1"))
	case protocol.CommandEngineResume:
		return encodeContent([]byte("setdigout 0"))
	case protocol.CommandCustom:
		data := cmd.String(protocol.CommandKeyData)
		if data == "" {
			return nil, ErrMissingData
		}
		if hexData.MatchString(data) {
			b, err := hex.DecodeString(data)
			if err != nil {
				return nil, err
			}
			return encodeContent(b)
		}
		return encodeContent(usASCII(data))
	}
	return nil, protocol.ErrUnsupportedCommand
}

// usASCII encodes like Java getBytes(US_ASCII): unmappable runes become '?'.
func usASCII(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r < 0x80 {
			out = append(out, byte(r))
		} else {
			out = append(out, '?')
		}
	}
	return out
}
