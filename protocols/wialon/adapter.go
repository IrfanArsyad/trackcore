package wialon

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.WialonProtocol@45ae7321:
// TCP uses LineBasedFrameDecoder(MAX_FRAME_LENGTH_LARGE); UDP passes each
// datagram to the decoder unchanged.

import (
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// Adapter is the Wialon IPS adapter. It is stateless; per-connection state
// lives in protocol.Session.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Frame implements protocol.Adapter: one line terminated by "\n" (the
// delimiter, optionally preceded by "\r", is part of the frame and stripped
// by Decode). Lines longer than MaxFrame report ErrFrameTooLarge.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return framing.Delimited(buf, []byte{'\n'}, MaxFrame-1)
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return decode(frame, s)
}

// Encode implements protocol.Adapter.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	return encode(cmd)
}
