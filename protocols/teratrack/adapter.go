package teratrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.TeraTrackProtocol@45ae7321
// (pipeline: JsonFrameDecoder).

import (
	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// Frame is JsonFrameDecoder.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	return groupc.FrameJSON(buf, MaxFrame)
}

// Encode: TeraTrack declares no commands upstream.
func (a *Adapter) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	return nil, groupc.Unsupported(cmd)
}
