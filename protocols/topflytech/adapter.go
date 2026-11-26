package topflytech

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TopflytechProtocol@45ae7321
// (pipeline: CharacterDelimiterFrameDecoder(MAX_FRAME_LENGTH, ')'),
// StringDecoder, TopflytechProtocolDecoder).
//
// Material modifications: the returned frame includes the ')' delimiter,
// which Decode strips (Netty strips it in the frame decoder); oversize data
// is ErrFrameTooLarge instead of a discard-until-delimiter.

import (
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// Encode implements protocol.Adapter. Upstream TopflytechProtocol declares
// no commands and has no encoder.
func (a *Adapter) Encode(protocol.Command, *protocol.Session) ([]byte, error) {
	return nil, protocol.ErrUnsupportedCommand
}

// Frame implements protocol.Adapter: the frame ends at the first ')'.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return framing.Delimited(buf, []byte{')'}, maxPayload)
}
