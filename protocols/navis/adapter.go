package navis

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.NavisFrameDecoder@45ae7321.
// Modifications (reviewed, see PARITY.md): FLEX frames are cut at their
// computed length (upstream returns all buffered bytes); in FLEX mode an
// NTCB frame ('@') is still recognised and unknown FLEX types are invalid
// (upstream waits forever); frames are bounded by MaxFrame.

import (
	"fmt"

	"trackcore/internal/protocol"
)

const (
	ntcbHeaderLength = 16
	ntcbLengthOffset = 12
	flexHeaderLength = 2
)

// state is the per-connection NavisProtocolDecoder state.
type state struct {
	prefix           []byte
	deviceUniqueID   uint32
	serverID         uint32
	flexDataSize     int
	flexBitFieldSize int
	flexBitField     [32]byte
}

const (
	stateKey = "navis.state"
	// frameFlexKey holds the frame decoder's own FLEX record size
	// (NavisFrameDecoder.flexDataSize); fixtures may preset it like
	// upstream frameDecoder.setFlexDataSize.
	frameFlexKey = "navis.frameFlexDataSize"
)

func getState(s *protocol.Session) *state {
	if s == nil {
		return &state{}
	}
	if v, ok := s.Value(stateKey); ok {
		if st, ok := v.(*state); ok {
			return st
		}
	}
	st := &state{}
	s.SetValue(stateKey, st)
	return st
}

func frameFlexSize(s *protocol.Session) int {
	if s == nil {
		return 0
	}
	v, _ := s.Value(frameFlexKey)
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	}
	return 0
}

// Frame implements protocol.Adapter (NavisFrameDecoder.decode).
func (a *Adapter) Frame(buf []byte, s *protocol.Session) (int, error) {
	if len(buf) == 0 {
		return 0, protocol.ErrNeedMore
	}
	if buf[0] == 0x7F {
		return 1, nil // keep alive
	}
	flexDataSize := frameFlexSize(s)
	if flexDataSize == 0 && s != nil {
		// upstream copies the decoder's negotiated size once
		if v, ok := s.Value(stateKey); ok {
			if st, ok := v.(*state); ok && st.flexDataSize > 0 {
				flexDataSize = st.flexDataSize
				s.SetValue(frameFlexKey, flexDataSize)
			}
		}
	}
	if flexDataSize > 0 && buf[0] != '@' {
		return flexFrame(buf, flexDataSize)
	}
	if len(buf) < ntcbHeaderLength {
		return 0, protocol.ErrNeedMore
	}
	length := ntcbHeaderLength + (int(buf[ntcbLengthOffset]) | int(buf[ntcbLengthOffset+1])<<8)
	if length > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) >= length {
		return length, nil
	}
	return 0, protocol.ErrNeedMore
}

func flexFrame(buf []byte, flexDataSize int) (int, error) {
	if len(buf) <= flexHeaderLength {
		return 0, protocol.ErrNeedMore
	}
	if buf[0] != '~' {
		return 0, fmt.Errorf("%w: navis: unexpected FLEX byte 0x%02x", protocol.ErrInvalidFrame, buf[0])
	}
	length := 0
	count := int(int8(buf[flexHeaderLength])) // Java getByte is signed
	switch buf[1] {
	case 'A': // FLEX 1.0
		if count < 0 {
			return 0, fmt.Errorf("%w: navis: negative FLEX record count", protocol.ErrInvalidFrame)
		}
		length = flexDataSize*count + 1 + 1
	case 'T':
		length = flexDataSize + 4 + 1
	case 'C':
		length = flexDataSize + 1
	case 'E': // FLEX 2.0 extra packages
		length++
		for i := 0; i < count; i++ {
			if len(buf) > flexHeaderLength+length+1 {
				length += (int(buf[length+flexHeaderLength])<<8 | int(buf[length+flexHeaderLength+1])) + 2
				if flexHeaderLength+length > MaxFrame {
					return 0, protocol.ErrFrameTooLarge
				}
			} else {
				return 0, protocol.ErrNeedMore
			}
		}
		length++
	case 'X':
		if len(buf) < flexHeaderLength+2 {
			return 0, protocol.ErrNeedMore
		}
		length = (int(buf[flexHeaderLength]) | int(buf[flexHeaderLength+1])<<8) + 4 + 1
	default:
		return 0, fmt.Errorf("%w: navis: unknown FLEX type %q", protocol.ErrInvalidFrame, buf[:2])
	}
	total := flexHeaderLength + length
	if total > MaxFrame {
		return 0, protocol.ErrFrameTooLarge
	}
	if len(buf) >= total {
		return total, nil
	}
	return 0, protocol.ErrNeedMore
}

// Decode implements protocol.Adapter.
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	return decode(frame, s)
}

// Encode implements protocol.Adapter.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	return encode(cmd)
}
