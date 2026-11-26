package navis

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// negotiation vectors from NavisProtocolDecoderTest (FLEX 1.0 and 3.0).
var (
	handshake = binary.MustHex("404E5443010000007B000000130044342A3E533A383631373835303035323035303739")
	neg10     = binary.MustHex("404e544301000000aaecf6021300c8712a3e464c4558b00a0a45ffff300a08080f8388")
	neg30     = binary.MustHex("404e544301000000000000002a005e6c2a3e464c4558b01e1efffffe300a08080ffffe08000000580028002bc0000000000000b4000000000000")
)

// identified returns a session after handshake and FLEX negotiation.
func identified(t testing.TB, neg []byte) *protocol.Session {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	for _, f := range [][]byte{handshake, neg} {
		res, err := a.Decode(f, s)
		if err != nil {
			t.Fatal(err)
		}
		if res.Identify != "" {
			s.UniqueID = res.Identify
		}
	}
	return s
}

// TestRobustSeeds runs the robustness invariants over every fixture input
// and its malformed mutations.
func TestRobustSeeds(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	m := a.Manifest()
	for _, s := range seeds {
		protocoltest.CheckRobust(t, a, m, s)
		for _, mu := range protocoltest.Mutations(s) {
			protocoltest.CheckRobust(t, a, m, mu)
			for _, neg := range [][]byte{neg10, neg30} {
				robustSession(t, a, identified(t, neg), mu)
			}
		}
	}
}

// robustSession frames and decodes data on an identified, negotiated
// session: no panics, frames within bounds, bounded replies.
func robustSession(t testing.TB, a *Adapter, s *protocol.Session, data []byte) {
	t.Helper()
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
		res, derr := a.Decode(buf[:n], s)
		if derr == nil && res != nil {
			for _, r := range res.Responses {
				if len(r) > 64 {
					t.Fatalf("reply of %d bytes", len(r))
				}
			}
		}
		buf = buf[n:]
	}
	_, _ = a.Decode(data, s)
}

func TestOversizeFlexFrames(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.SetValue(frameFlexKey, 733) // largest FLEX 3.0 record
	// 127 records of 733 bytes fit; the frame is awaited, not rejected
	if _, err := a.Frame([]byte{'~', 'A', 127, 0}, s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("largest array: %v", err)
	}
	s.SetValue(frameFlexKey, 800)
	if _, err := a.Frame([]byte{'~', 'A', 127, 0}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize array: %v", err)
	}
	// ~E: two 65535-byte records exceed MaxFrame before they are buffered
	buf := make([]byte, 3+2+65535+2)
	copy(buf, []byte{'~', 'E', 3, 0xff, 0xff})
	buf[3+2+65535] = 0xff
	buf[3+2+65535+1] = 0xff
	if _, err := a.Frame(buf, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize extra packages: %v", err)
	}
}

func TestFlexStateIsPerConnection(t *testing.T) {
	a := New()
	s1 := identified(t, neg10)
	s2 := protocoltest.NewSession(a.Manifest(), "tcp")
	frame := binary.MustHex("7e54040000000400000030129957405c000b00632f9857405ccace03021e129101a103000000000000c4005ba3fe3b00000000120046100000000000001aff7f000080bfffff80000080bfffffffff9f")
	if n, err := a.Frame(frame, s1); err != nil || n != len(frame) {
		t.Fatalf("negotiated session: %d %v", n, err)
	}
	if _, err := a.Frame(frame, s2); err == nil {
		t.Fatal("fresh session must not use another connection's FLEX size")
	}
}

func TestEncoderBounds(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{
		protocol.CommandKeyData: strings.Repeat("A", 0x10000)}}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize command: %v", err)
	}
	out, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{
		protocol.CommandKeyData: strings.Repeat("A", 0xFFFF)}}, s)
	if err != nil || len(out) != 16+0xFFFF {
		t.Fatalf("largest command: %d %v", len(out), err)
	}
	if n, err := a.Frame(out, s); err != nil || n != len(out) {
		t.Fatalf("encoded command must frame: %d %v", n, err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom}, s); err == nil {
		t.Fatal("custom without data")
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	out, _ = a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "é"}}, s)
	if !bytes.HasSuffix(out, []byte("?")) {
		t.Fatalf("non-ASCII must encode as '?': %x", out)
	}
}

// FuzzNavisSession fuzzes framing and decoding on identified sessions with
// negotiated FLEX 1.0 and 3.0 state (FuzzNavis only reaches unidentified
// sessions, which reject everything but the handshake).
func FuzzNavisSession(f *testing.F) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range seeds {
		f.Add(s)
	}
	a := New()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > protocoltest.MaxFuzzInput {
			data = data[:protocoltest.MaxFuzzInput]
		}
		for _, neg := range [][]byte{neg10, neg30} {
			robustSession(t, a, identified(t, neg), data)
		}
	})
}
