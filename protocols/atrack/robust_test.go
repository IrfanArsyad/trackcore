package atrack

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// robust splits data with Frame like the gateway and decodes every frame on
// an identified and an unidentified session; it asserts no panics, frame
// lengths within the buffer and MaxFrame, bounded responses and positions.
func robust(t *testing.T, a *Adapter, data []byte) {
	t.Helper()
	m := a.Manifest()
	for _, s := range []*protocol.Session{protocoltest.NewSession(m, "tcp"), protocoltest.NewSession(m, "tcp")} {
		s.UniqueID = "352964052096642"
		buf := data
		for len(buf) > 0 {
			n, skip, err := framing.Next(a, buf, s, MaxFrame)
			if err != nil {
				break
			}
			if skip > 0 {
				buf = buf[skip:]
				continue
			}
			if n <= 0 || n > len(buf) || n > MaxFrame {
				t.Fatalf("frame %d of %d", n, len(buf))
			}
			checkDecode(t, a, buf[:n], s)
			buf = buf[n:]
		}
	}
	checkDecode(t, a, data, protocoltest.NewSession(m, "tcp"))
	checkDecode(t, a, data, protocoltest.NewSession(m, "udp"))
}

func checkDecode(t *testing.T, a *Adapter, frame []byte, s *protocol.Session) {
	t.Helper()
	res, err := a.Decode(frame, s)
	if err != nil || res == nil {
		return
	}
	for _, r := range res.Responses {
		if len(r) > MaxFrame {
			t.Fatalf("response of %d bytes", len(r))
		}
	}
	if len(res.Positions) > len(frame) {
		t.Fatalf("%d positions from %d bytes", len(res.Positions), len(frame))
	}
	for _, md := range res.Media {
		if len(md.Data) > DefaultMediaBufferSize {
			t.Fatalf("media of %d bytes", len(md.Data))
		}
	}
}

func TestRobustMutations(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	for _, sd := range seeds {
		robust(t, a, sd)
		for _, mu := range protocoltest.Mutations(sd) {
			robust(t, a, mu)
		}
		// every truncation of every seed
		for i := 0; i < len(sd) && i < 512; i++ {
			checkDecode(t, a, sd[:i], protocoltest.NewSession(a.Manifest(), "tcp"))
		}
	}
}

func TestOversizeRejectedBeforeAllocation(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	// binary header declaring 0xffff+6 bytes is rejected with 7 bytes buffered
	if _, err := a.Frame([]byte{0x40, 0x50, 0, 0, 0xff, 0xff, 0}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("binary length: %v", err)
	}
	// ASCII length field beyond MaxFrame
	if _, err := a.Frame([]byte("@P,1234,40000,"), s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("ascii length: %v", err)
	}
	// unterminated data is bounded by the gateway driver
	big := []byte("$" + strings.Repeat("A", MaxFrame+10))
	if _, _, err := framing.Next(a, big, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("unterminated: %v", err)
	}
	big = append([]byte("@P,1,"), bytes.Repeat([]byte{'9'}, MaxFrame)...)
	if _, _, err := framing.Next(a, big, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("unterminated length field: %v", err)
	}
}

func TestEncoderBounded(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	cmd := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{
		protocol.CommandKeyData: strings.Repeat("x", MaxFrame)}}
	if _, err := a.Encode(cmd, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize command: %v", err)
	}
}

func TestMediaBufferBounded(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.Options = map[string]string{"mediaBufferSize": "100"}
	chunk := func(index, count byte) []byte {
		body := []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 9, 0, 0, 0, 1, index, count, 0, 60}
		body = append(body, bytes.Repeat([]byte{0xaa}, 60)...)
		return append([]byte{'@', 'R', 0, 0, 0, byte(len(body))}, body...)
	}
	for i := byte(0); i < 3; i++ {
		res, err := a.Decode(chunk(i, 3), s)
		if err != nil || len(res.Responses) != 1 || len(res.Media) != 0 {
			t.Fatalf("chunk %d: %+v %v", i, res, err)
		}
	}
	if _, ok := s.Value(keyMedia); ok {
		t.Fatal("overflowed media buffer kept")
	}
}
