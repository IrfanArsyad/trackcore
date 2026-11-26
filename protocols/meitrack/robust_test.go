package meitrack

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants (no panic, bounded frames
// and responses, byte-by-byte framing equivalence) over every fixture input
// and its mutations.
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
		}
	}
}

// TestOversizeFrame: a declared length above 32 KiB is rejected before any
// buffering; a buffer without ',' is bounded by framing.Next.
func TestOversizeFrame(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Frame([]byte("$$A40000,123456789012345,AAA"), s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected too large, got %v", err)
	}
	noComma := bytes.Repeat([]byte("$"), MaxFrame)
	if _, _, err := framing.Next(a, noComma, s, 0); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("unbounded buffer: %v", err)
	}
	if _, err := a.Frame([]byte("$$A"), s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("short buffer: %v", err)
	}
}

// TestPhotoBound: photo reassembly stops at mediaBufferSize.
func TestPhotoBound(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.Options = map[string]string{"mediaBufferSize": "64"}
	chunk := func(i int) []byte {
		body := fmt.Sprintf(",123456789012345,D00,p.jpg,100,%d,%s*", i, strings.Repeat("x", 40))
		return []byte(fmt.Sprintf("$$A%d%s00\r\n", len(body)+4, body))
	}
	if _, err := a.Decode(chunk(0), s); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Decode(chunk(1), s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected bound, got %v", err)
	}
	if _, ok := s.Value(keyMedia); ok {
		t.Fatal("media buffer must be dropped after overflow")
	}
}

// TestArbitraryInput decodes hostile frames on identified and unidentified
// sessions over both transports without panicking.
func TestArbitraryInput(t *testing.T) {
	a := New()
	inputs := []string{
		"", ",", ",,", "$$A10,", "$$A10,123456789012345", "$$A10,123456789012345,", "$$A10,123456789012345,D82",
		"$$A10,123456789012345,D00,a,b,c,d", "$$A10,123456789012345,D00,a,1,0,", "$$A10,123456789012345,CCC",
		"$$A10,123456789012345,CCE,", "$$A10,123456789012345,CCE,\x00\x00\x00\x00\x01\x00\xff\xff\x00\x00\x05",
		"$$A10,123456789012345,CCE,\x00\x00\x00\x00\x01\x00\x10\x00\x00\x00\x00\x00\x00\x01\xfe\x31\x10\x02\x00abc",
		"$$F160,861412043027965,AAA,22,45.499458,-82.493581,220718171428,V,0,0,0,0,0.0,0,99999999999,119812,302|220|D8D6|FFFFFFFFF,0000,0000|0000|0000|0191|0573,,,3,,002134,0,0*FA",
		"$$V177,863835026871173,AAA,35,34.516428,10.470160,170915154043,A,9,12,68,74,0.9,9,1988259,525882,605|2|008C|0007B5A6,0200,0003|0000|0000|01A6|0571,00000001,,1,0000,06FB2E,360,511*74",
		"$$S214,864507031219974,AAA,109,13.844643,100.644395,171207021520,A,10,28,0,31,0.8,6,390,421327,520|0|0016|000F2DB0,8400,0000|0000|0000|018D|04C6,,,108,0000,,6,0,,,,,1|2*12",
	}
	for _, tr := range []string{"tcp", "udp"} {
		for _, id := range []string{"", "123456789012345"} {
			for _, model := range []string{"", "MT90", "T1"} {
				for _, in := range inputs {
					s := protocoltest.NewSession(a.Manifest(), tr)
					s.UniqueID = id
					s.Model = model
					_, _ = a.Decode([]byte(in), s)
				}
			}
		}
	}
}

// TestEncoderNeedsIdentity: commands embed the IMEI.
func TestEncoderNeedsIdentity(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandPositionSingle}, s); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("expected not identified, got %v", err)
	}
}
