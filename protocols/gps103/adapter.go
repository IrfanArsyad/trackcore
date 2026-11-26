package gps103

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Gps103Protocol@45ae7321
// (pipeline: CharacterDelimiterFrameDecoder(MAX_FRAME_LENGTH_LARGE, false,
// "\r\n", "\n", ";", "*") on TCP, none on UDP).

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

var delimiters = []string{"\r\n", "\n", ";", "*"}

// Frame returns the first delimited frame including its delimiter.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return groupc.FrameDelimited(buf, maxPayload, delimiters...)
}
