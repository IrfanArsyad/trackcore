package meitrack

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.MeitrackFrameDecoder@45ae7321.
// Modification: a declared length above MaxFrame is rejected immediately
// (upstream keeps buffering until MAX_FRAME_LENGTH_LARGE bytes are readable
// and then fails with TooLongFrameException).

import (
	"bytes"
	"fmt"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupb"
)

// Adapter is the Meitrack adapter. It is stateless; per-connection state
// (photo reassembly) lives in protocol.Session.Values.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var _ protocol.Adapter = (*Adapter)(nil)

// Frame implements protocol.Adapter (MeitrackFrameDecoder): the frame
// length is the offset of the first ',' plus the decimal length that
// follows the 3-byte "$$<flag>" header.
func (a *Adapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if len(buf) < 10 {
		return 0, protocol.ErrNeedMore
	}
	index := bytes.IndexByte(buf, ',')
	if index < 0 {
		return 0, protocol.ErrNeedMore
	}
	if index < 3 {
		return 0, fmt.Errorf("%w: meitrack length field missing", protocol.ErrInvalidFrame)
	}
	v, err := groupb.ParseInt(string(buf[3:index]))
	if err != nil {
		return 0, fmt.Errorf("%w: meitrack length %q", protocol.ErrInvalidFrame, buf[3:index])
	}
	length := index + v
	if length <= 0 { // empty/negative slice: Netty DecoderException upstream
		return 0, fmt.Errorf("%w: meitrack length %d", protocol.ErrInvalidFrame, v)
	}
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	d := &decoder{s: s, buf: frame, res: &protocol.Result{AckPolicy: protocol.AckAfterCommit}}
	return d.decode()
}

// Encode implements protocol.Adapter.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	return encode(cmd, s)
}
