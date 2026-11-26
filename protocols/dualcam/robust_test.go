package dualcam

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants over every fixture input
// and its malformed mutations, on fresh and on identified sessions.
func TestRobustSeeds(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	m := a.Manifest()
	ident := protocoltest.NewSession(m, "tcp")
	ident.UniqueID = "352093082280724"
	for _, s := range seeds {
		protocoltest.CheckRobust(t, a, m, s)
		for _, mu := range protocoltest.Mutations(s) {
			protocoltest.CheckRobust(t, a, m, mu)
			_, _ = a.Decode(mu, ident)
		}
	}
}

func dataFrame(payload []byte) []byte {
	f := make([]byte, 4, 6+len(payload))
	binary.BigEndian.PutUint16(f, msgData)
	binary.BigEndian.PutUint16(f[2:], uint16(len(payload)+2))
	return append(append(f, payload...), 0, 0) // trailing 2 bytes as in the upstream DATA vector
}

// TestMediaBufferBound: a transfer larger than mediaBufferSize is dropped
// with ErrFrameTooLarge and never grows past the bound.
func TestMediaBufferBound(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.UniqueID = "1"
	s.Options = map[string]string{"mediaBufferSize": "1000"}
	// byte transfer of 100000 bytes (>= 8192: byte counting)
	start := []byte{0, 1, 0, 6, 0, 1, 0x86, 0xa0, 0, 0}
	if _, err := a.Decode(start, s); err != nil {
		t.Fatal(err)
	}
	chunk := dataFrame(bytes.Repeat([]byte{0xab}, 600))
	if _, err := a.Decode(chunk, s); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Decode(chunk, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
	if st := stateOf(s); st.hasMedia || len(st.media) != 0 {
		t.Fatal("transfer must be dropped")
	}
	if _, err := a.Decode(chunk, s); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("data after drop must be rejected like upstream NPE, got %v", err)
	}
}

// TestByteTransferCompletes: byte-counted transfers complete when the
// announced size is reached and request the next file.
func TestByteTransferCompletes(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	init := protocoltest.MustUnhex(t, "000000050001403a4abaa31450000400") // bit 28: %videof
	res, err := a.Decode(init, s)
	if err != nil || res.Identify == "" {
		t.Fatalf("init: %v %+v", err, res)
	}
	if got := protocoltest.Hex(res.Responses[0]); got != "00080007"+protocoltest.Hex([]byte("%videof")) {
		t.Fatalf("file request %s", got)
	}
	s.UniqueID = res.Identify
	start := []byte{0, 1, 0, 6, 0, 0, 0x30, 0x00, 0, 0} // 12288 bytes
	res, _ = a.Decode(start, s)
	if got := protocoltest.Hex(res.Responses[0]); got != "0002000400000000" {
		t.Fatalf("resume %s", got)
	}
	var out *protocol.Result
	for i := 0; i < 3; i++ {
		out, err = a.Decode(dataFrame(bytes.Repeat([]byte{byte(i)}, 4096)), s)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(out.Media) != 1 || len(out.Media[0].Data) != 12288 || out.Media[0].ContentType != "video/h265" {
		t.Fatalf("media %+v", out.Media)
	}
	if v, _ := out.Positions[0].Attributes[protocol.KeyVideo].(string); v != out.Media[0].Name || !out.Positions[0].Outdated {
		t.Fatalf("position %+v", out.Positions[0])
	}
	if got := protocoltest.Hex(out.Responses[0]); got != "0009" {
		t.Fatalf("init request %s", got)
	}
}

// TestOversizeRejectedBeforeAllocation: declared lengths above MaxFrame
// fail immediately.
func TestOversizeRejectedBeforeAllocation(t *testing.T) {
	a := New()
	if _, err := a.Frame([]byte{0, 4, 0xff, 0xff}, nil); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
	if _, _, err := framing.Next(a, []byte{0, 4, 0x7f, 0xf0, 1, 2}, nil, 0); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial in-bound frame: %v", err)
	}
}

func TestEncodeCustomHex(t *testing.T) {
	a := New()
	out, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": "0009"}}, nil)
	if err != nil || protocoltest.Hex(out) != "0009" {
		t.Fatalf("custom: %x %v", out, err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandRequestPhoto}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
}
