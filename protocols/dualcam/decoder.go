package dualcam

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.DualcamProtocolDecoder
// and org.traccar.BaseMediaProtocolDecoder@45ae7321.
// Modifications: decoder fields (uniqueId, dataSize, dataCurrent, video,
// media buffer) live in protocol.Session.Values; the completed file is
// returned as protocol.Media (upstream MediaManager.writeFile) named like
// upstream (yyyyMMddHHmmss.<ext>, session clock); the media buffer is
// bounded by option mediaBufferSize; malformed frames (upstream
// IndexOutOfBounds/NullPointer exceptions) return protocol.ErrInvalidFrame.

import (
	"fmt"
	"strconv"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/protocols/internal/groupb"
)

// Message types.
const (
	msgInit         = 0
	msgStart        = 1
	msgResume       = 2
	msgSync         = 3
	msgData         = 4
	msgComplete     = 5
	msgFileRequest  = 8
	msgInitRequest  = 9
	msgPathRequest  = 0x000C
	msgPathResponse = 0x000D
)

const keyState = "dualcam.state"

// state mirrors the DualcamProtocolDecoder instance fields.
type state struct {
	uniqueID    string
	dataSize    int32
	dataCurrent int32
	video       bool
	media       []byte
	hasMedia    bool
}

func (st *state) isPacketData() bool { return st.dataSize < 8192 }

func stateOf(s *protocol.Session) *state {
	if v, ok := s.Value(keyState); ok {
		if st, ok := v.(*state); ok {
			return st
		}
	}
	st := &state{}
	s.SetValue(keyState, st)
	return st
}

func mediaLimit(s *protocol.Session) int {
	if v, err := strconv.Atoi(s.Option("mediaBufferSize", "")); err == nil && v > 0 {
		return v
	}
	return DefaultMediaBufferSize
}

func u16(v int) []byte { return []byte{byte(v >> 8), byte(v)} }

// asciiField re-encodes bytes like Java US_ASCII decode + encode
// (non-ASCII becomes '?', one byte per char).
func asciiField(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 0x80 {
			c = '?'
		}
		out[i] = c
	}
	return out
}

// Decode implements protocol.Adapter (DualcamProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	typ := int(r.U16())
	if err := r.Err(); err != nil {
		return nil, err
	}
	res := &protocol.Result{AckPolicy: protocol.AckAfterCommit}
	if typ != msgInit && s.UniqueID == "" {
		return res, nil // no device session: upstream returns null
	}
	st := stateOf(s)
	switch typ {
	case msgInit:
		r.U16() // protocol id
		uniqueID := strconv.FormatInt(r.I64(), 10)
		settings := uint64(r.U32())
		if err := r.Err(); err != nil {
			return nil, err
		}
		st.uniqueID = uniqueID
		res.Identify = uniqueID
		var resp []byte
		switch {
		case binary.Check(settings, 25):
			resp = append(u16(msgPathRequest), append(u16(2), u16(0)...)...)
		case binary.Between(settings, 26, 30) > 0:
			var file string
			switch {
			case binary.Check(settings, 26):
				st.video, file = false, "%photof"
			case binary.Check(settings, 27):
				st.video, file = false, "%photor"
			case binary.Check(settings, 28):
				st.video, file = true, "%videof"
			default:
				st.video, file = true, "%videor"
			}
			resp = append(append(u16(msgFileRequest), u16(len(file))...), file...)
		default:
			resp = u16(msgInit)
		}
		res.Responses = [][]byte{resp}
	case msgStart:
		r.U16() // length
		size := r.I32()
		if err := r.Err(); err != nil {
			return nil, err
		}
		st.dataSize = size
		st.dataCurrent = 0
		if st.isPacketData() {
			st.dataCurrent = 1
		}
		st.media, st.hasMedia = nil, true // newMediaBuffer
		w := binary.NewWriter(8)
		w.U16(msgResume)
		w.U16(4)
		w.U32(uint32(st.dataCurrent))
		res.Responses = [][]byte{append([]byte(nil), w.Bytes()...)}
	case msgData:
		length := int(r.U16()) - 2
		if err := r.Err(); err != nil {
			return nil, err
		}
		if !st.hasMedia {
			return nil, fmt.Errorf("%w: dualcam data without start", protocol.ErrInvalidFrame)
		}
		if length < 0 {
			return nil, fmt.Errorf("%w: dualcam data length %d", protocol.ErrInvalidFrame, length)
		}
		chunk := r.Read(length)
		if err := r.Err(); err != nil {
			return nil, err
		}
		if limit := mediaLimit(s); len(st.media)+len(chunk) > limit {
			st.media, st.hasMedia = nil, false
			return nil, fmt.Errorf("%w: dualcam media exceeds %d bytes", protocol.ErrFrameTooLarge, limit)
		}
		st.media = append(st.media, chunk...)
		var finished bool
		if st.isPacketData() {
			finished = st.dataCurrent == st.dataSize
			st.dataCurrent++
		} else {
			finished = st.dataCurrent+int32(length) == st.dataSize
			st.dataCurrent += int32(length)
		}
		if finished {
			completeMedia(s, st, res)
		}
	case msgComplete:
		if st.hasMedia {
			completeMedia(s, st, res)
		}
	case msgPathResponse:
		n := int(r.U16())
		file := r.Read(n)
		if err := r.Err(); err != nil {
			return nil, err
		}
		resp := append(append(u16(msgFileRequest), u16(n)...), asciiField(file)...)
		res.Responses = [][]byte{resp}
	case msgResume, msgSync:
		// ignored upstream (default branch)
	}
	return res, nil
}

// completeMedia is DualcamProtocolDecoder.completeMedia.
func completeMedia(s *protocol.Session, st *state, res *protocol.Result) {
	p := protocol.Position{Attributes: map[string]any{}}
	groupb.LastLocation(&p, nil)
	now := s.Time()
	ext, ct, key := "jpg", "image/jpeg", protocol.KeyImage
	if st.video {
		ext, ct, key = "h265", "video/h265", protocol.KeyVideo
	}
	name := now.Format("20060102150405") + "." + ext
	p.Set(key, name)
	uid := s.UniqueID
	if uid == "" {
		uid = st.uniqueID
	}
	res.Positions = append(res.Positions, p)
	res.Media = append(res.Media, protocol.Media{UniqueID: uid, ContentType: ct, Name: name, Data: st.media,
		Time: now, PositionIndex: len(res.Positions) - 1})
	st.media, st.hasMedia = nil, false
	res.Responses = append(res.Responses, u16(msgInitRequest))
}
