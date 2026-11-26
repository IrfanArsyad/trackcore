package xexun2

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants (no panic, bounded frames
// and responses, incremental framing equivalence) over every fixture input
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
		}
	}
}

// TestOversizeRejectedBeforeAllocation: a start flag followed by MaxFrame
// bytes without an end flag is reported as too large.
func TestOversizeRejectedBeforeAllocation(t *testing.T) {
	buf := append([]byte{0xfa, 0xaf}, bytes.Repeat([]byte{0x11}, MaxFrame)...)
	if _, err := New().Frame(buf, nil); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("Frame err = %v", err)
	}
	if _, _, err := framing.Next(New(), buf, nil, 0); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("Next err = %v", err)
	}
	// below the bound more data is awaited
	if _, err := New().Frame(buf[:100], nil); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial err = %v", err)
	}
}

// TestDecodeArbitraryBytes: arbitrary frames on identified and unidentified
// sessions never panic and malformed input is an invalid-frame error.
func TestDecodeArbitraryBytes(t *testing.T) {
	a := New()
	m := a.Manifest()
	inputs := [][]byte{
		nil, {0xfa}, {0xfa, 0xaf}, {0xfa, 0xaf, 0xfa, 0xaf}, bytes.Repeat([]byte{0xfb, 0xbf}, 40),
		append([]byte{0xfa, 0xaf, 0x00, 0x14}, bytes.Repeat([]byte{0xff}, 64)...),
	}
	for _, in := range inputs {
		for _, uid := range []string{"", "862205051234567"} {
			s := protocoltest.NewSession(m, "tcp")
			s.UniqueID = uid
			res, err := a.Decode(in, s)
			if err != nil && !errors.Is(err, protocol.ErrInvalidFrame) {
				t.Fatalf("%x: unexpected error class %v", in, err)
			}
			if err == nil && res == nil {
				t.Fatalf("%x: nil result without error", in)
			}
		}
	}
}

// TestEncoderBounds: oversize commands and non-hex identities are rejected,
// the largest accepted command fits MaxFrame after escaping.
func TestEncoderBounds(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.UniqueID = "123456789012345"
	data := strings.Repeat("\xfa\xaf", maxContent/2) // non-ASCII -> '?'
	out, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: data}}, s)
	if err != nil || len(out) > MaxFrame {
		t.Fatalf("max command: %d bytes, %v", len(out), err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom,
		Attributes: map[string]any{protocol.CommandKeyData: strings.Repeat("a", maxContent+1)}}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	s.UniqueID = "not-hex"
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandPowerOff}, s); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("bad id: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandPowerOff}, nil); err == nil {
		t.Fatal("nil session must fail")
	}
}
