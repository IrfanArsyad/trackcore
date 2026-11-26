package navis

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisProtocolEncoder@45ae7321
// and NavisProtocolDecoder.encodeContent. Modification: the content is
// bounded so the 16-bit NTCB length field cannot overflow.

import (
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// maxContent keeps the frame within the 16-bit length field and MaxFrame.
const maxContent = 0xFFFF

// encodeContent is NavisProtocolDecoder.encodeContent: "@NTC", receiver,
// sender, length, data XOR, header XOR, content.
func encodeContent(receiver, sender uint32, content []byte) ([]byte, error) {
	if len(content) > maxContent {
		return nil, fmt.Errorf("%w: navis command longer than %d bytes", protocol.ErrFrameTooLarge, maxContent)
	}
	w := binary.NewWriter(16 + len(content))
	w.String("@NTC")
	w.U32LE(receiver)
	w.U32LE(sender)
	w.U16LE(uint16(len(content)))
	w.U8(checksum.XOR(content))
	w.U8(checksum.XOR(w.Bytes()))
	w.Write(content)
	out, err := w.Result()
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), out...), nil
}

// asciiBytes encodes like Unpooled.copiedBuffer(s, US_ASCII): non-ASCII -> '?'.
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

// encode is NavisProtocolEncoder.encodeCommand (custom: receiver 0, sender 1).
func encode(cmd protocol.Command) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandCustom:
		data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
		if !ok {
			return nil, fmt.Errorf("%w: navis custom command requires attribute data", protocol.ErrInvalidFrame)
		}
		return encodeContent(0, 1, asciiBytes(data))
	}
	return nil, fmt.Errorf("%w: navis %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
