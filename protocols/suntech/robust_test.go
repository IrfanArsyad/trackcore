package suntech

import (
	"bytes"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants (no panic, frames within
// bounds, bounded responses) over every fixture input and its mutations.
func TestRobustSeeds(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	m := a.Manifest()
	for _, s := range seeds {
		for _, in := range append([][]byte{s, append(append([]byte(nil), s...), '\r')}, protocoltest.Mutations(s)...) {
			robust(t, a, m, in)
		}
	}
}

// robust mirrors protocoltest.CheckRobust without the byte-by-byte framing
// equivalence (see FuzzSuntech) and additionally decodes on an identified
// session.
func robust(t *testing.T, a *Adapter, m protocol.Manifest, data []byte) {
	t.Helper()
	s := protocoltest.NewSession(m, "tcp")
	frames, _, err := framing.Split(a, data, s, MaxFrame)
	if err != nil && !errors.Is(err, protocol.ErrNeedMore) && !errors.Is(err, protocol.ErrInvalidFrame) &&
		!errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("unexpected framing error %v", err)
	}
	for _, fr := range frames {
		if len(fr) == 0 || len(fr) > MaxFrame {
			t.Fatalf("frame length %d", len(fr))
		}
		if res, derr := a.Decode(fr, s); derr == nil && res != nil && len(res.Responses) != 0 {
			t.Fatalf("suntech never responds, got %d responses", len(res.Responses))
		}
	}
	id := protocoltest.NewSession(m, "tcp")
	id.UniqueID = "123456789"
	_, _ = a.Decode(data, id)
	_, _ = a.Decode(data, protocoltest.NewSession(m, "tcp"))
}

// TestOversize checks that unbounded inputs are rejected before buffering
// more than MaxFrame bytes.
func TestOversize(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	text := bytes.Repeat([]byte("A"), MaxFrame+10)
	if _, _, err := framing.Next(a, text, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("text without CR: %v", err)
	}
	if _, _, err := framing.Next(a, text[:MaxFrame-1], s, MaxFrame); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial text: %v", err)
	}
	late := append(bytes.Repeat([]byte("A"), MaxFrame+1), '\r')
	if _, _, err := framing.Next(a, late, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("text with late CR: %v", err)
	}
	// CR LF pairs do not end a frame; an all-CRLF stream is still bounded
	crlf := bytes.Repeat([]byte("A\r\n"), MaxFrame/3+10)
	if _, _, err := framing.Next(a, crlf, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("CR LF stream: %v", err)
	}
	// the largest zip frame is accepted, its declared length is respected
	zip := make([]byte, MaxFrame)
	zip[0], zip[1], zip[2] = 0x02, 0x7f, 0xff
	if n, _, err := framing.Next(a, zip, s, MaxFrame); err != nil || n != MaxFrame {
		t.Fatalf("max zip frame: %d %v", n, err)
	}
	if _, _, err := framing.Next(a, zip[:100], s, MaxFrame); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial zip: %v", err)
	}
	if _, _, err := framing.Next(a, []byte{0x02, 0x80, 0x00}, s, MaxFrame); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("negative zip length: %v", err)
	}
	// crash report reassembly is bounded
	chunk := append([]byte("CRR;0910000063;1;9;0150"), bytes.Repeat([]byte{0}, 30000)...)
	chunk = append(chunk, ";AB"...)
	var last error
	for i := 0; i < 4 && last == nil; i++ {
		_, last = a.Decode(chunk, s)
	}
	if !errors.Is(last, protocol.ErrFrameTooLarge) {
		t.Fatalf("crash buffer not bounded: %v", last)
	}
	if _, ok := s.Values[valCrash]; ok {
		t.Fatal("crash buffer not reset")
	}
}

// TestEncoderBounds checks command size limits and identity requirements.
func TestEncoderBounds(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandRebootDevice}, s); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("unidentified: %v", err)
	}
	s.UniqueID = "123456"
	big := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": string(bytes.Repeat([]byte("x"), 2000))}}
	if _, err := a.Encode(big, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("custom bound: %v", err)
	}
	long := protocol.Command{Type: protocol.CommandOutputControl, Attributes: map[string]any{"data": "1", "index": string(bytes.Repeat([]byte("9"), 2000))}}
	if _, err := a.Encode(long, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("legacy bound: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom}, s); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("custom without data: %v", err)
	}
}

// TestDecodeArbitrary decodes short and degenerate buffers on fresh and
// identified sessions.
func TestDecodeArbitrary(t *testing.T) {
	a := New()
	m := a.Manifest()
	for _, in := range [][]byte{
		{}, {0x02}, {0x00}, {0x81, 0x00}, {'\r'}, []byte("S"), []byte("ST9"), []byte("ST4xxSTT"), []byte("CRR;"),
		[]byte("ST300UEX;1;45;311;20220701;18:42:08;14c943;-1;-1;0;0;0;0;0;0;100010;99999;x"),
		[]byte("UEX;1;03FFFFFF;161;3.0.9;0;20240506;15:52:55;0;724;11;4EDA;33;-5;-42;0;0;11;1;1;0;5;N=1"),
		[]byte("STT;1;FFFFFFFF;1"), []byte("BLE;1;82;1.0.0;20191203;17:00:51;1;1;99999999"),
	} {
		robust(t, a, m, in)
		protocoltest.CheckRobust(t, a, m, in)
	}
}
