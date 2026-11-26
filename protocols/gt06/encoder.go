package gt06

// Port of org.traccar.protocol.Gt06ProtocolEncoder (Traccar v6.17.0,
// Apache-2.0): commands are sent as 0x80 "online command" frames carrying
// an ASCII command string.

import (
	"fmt"
	"strings"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
)

// maxContent keeps the one-byte message length field from overflowing
// (1+1+4+content+2+2[+2] <= 255).
const maxContent = 255 - 12

// encodeContent is Gt06ProtocolEncoder.encodeContent.
func encodeContent(content string, language bool) ([]byte, error) {
	raw := asciiBytes(content)
	if len(raw) > maxContent {
		return nil, fmt.Errorf("%w: gt06 command longer than %d bytes", protocol.ErrFrameTooLarge, maxContent)
	}
	w := binary.NewWriter(len(raw) + 20)
	w.U16(0x7878)
	extra := 0
	if language {
		extra = 2
	}
	w.U8(uint8(1 + 1 + 4 + len(raw) + 2 + 2 + extra)) // message length
	w.U8(msgCommand0)
	w.U8(uint8(4 + len(raw))) // command length
	w.U32(0)
	w.Write(raw) // command
	if language {
		w.U16(2) // english language
	}
	w.U16(0) // message index
	w.U16(checksum.CRC16X25.Sum16(w.Bytes()[2:]))
	w.U8('\r')
	w.U8('\n')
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

// Encode implements protocol.Adapter (Gt06ProtocolEncoder.encodeCommand).
// Options: "alternative" selects DYD/HFYD with the device password,
// "devicePassword" (or command attribute devicePassword; default 123456),
// "language" appends the language field. Model "G109" uses DYD#/HFYD#.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	alternative := s.BoolOption("alternative", false)
	language := s.BoolOption("language", false)
	password := cmd.String(protocol.CommandKeyDevicePassword)
	if password == "" {
		password = s.Option("devicePassword", "123456")
	}
	model := s.Model
	switch cmd.Type {
	case protocol.CommandEngineStop:
		switch {
		case model == "G109":
			return encodeContent("DYD#", language)
		case alternative:
			return encodeContent("DYD,"+password+"#", language)
		default:
			return encodeContent("Relay,1#", language)
		}
	case protocol.CommandEngineResume:
		switch {
		case model == "G109":
			return encodeContent("HFYD#", language)
		case alternative:
			return encodeContent("HFYD,"+password+"#", language)
		default:
			return encodeContent("Relay,0#", language)
		}
	case protocol.CommandCustom:
		data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
		if !ok || strings.TrimSpace(data) == "" {
			return nil, fmt.Errorf("%w: gt06 custom command requires attribute data", protocol.ErrInvalidFrame)
		}
		return encodeContent(data, language)
	}
	return nil, fmt.Errorf("%w: gt06 %q", protocol.ErrUnsupportedCommand, cmd.Type)
}
