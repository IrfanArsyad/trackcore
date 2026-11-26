package atrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AtrackProtocolEncoder@45ae7321.
// Modification: commands longer than MaxFrame are rejected (bounded output).

import (
	"fmt"

	"trackcore/internal/protocol"
)

// encode renders a custom command as US-ASCII data followed by CRLF.
func encode(cmd protocol.Command) ([]byte, error) {
	if cmd.Type != protocol.CommandCustom {
		return nil, fmt.Errorf("%w: atrack %q", protocol.ErrUnsupportedCommand, cmd.Type)
	}
	data, ok := cmd.Attributes[protocol.CommandKeyData].(string)
	if !ok {
		return nil, fmt.Errorf("%w: atrack custom command requires attribute data", protocol.ErrInvalidFrame)
	}
	if len(data)+2 > MaxFrame {
		return nil, fmt.Errorf("%w: atrack command longer than %d bytes", protocol.ErrFrameTooLarge, MaxFrame)
	}
	out := make([]byte, 0, len(data)+2)
	for _, r := range data { // String.getBytes(US_ASCII): unmappable -> '?'
		if r < 0x80 {
			out = append(out, byte(r))
		} else {
			out = append(out, '?')
		}
	}
	return append(out, '\r', '\n'), nil
}
