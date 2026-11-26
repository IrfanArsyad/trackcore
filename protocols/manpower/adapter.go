package manpower

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.ManPowerProtocol@45ae7321
// (pipeline frame decoder; the protocol declares no commands, so Encode
// rejects every command type).

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Frame returns the next ';'-terminated frame.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) { return framer.Frame(buf) }

// Encode: ManPower declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
