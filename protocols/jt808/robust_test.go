package jt808

import (
	"bytes"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants (no panic, bounded frames
// and responses, incremental framing equivalence) over every fixture input
// and its mutations, plus hand-picked hostile inputs.
func TestRobustSeeds(t *testing.T) {
	a := New()
	m := a.Manifest()
	seeds, err := protocoltest.Seeds(wireCopy(t))
	if err != nil {
		t.Fatal(err)
	}
	hostile := [][]byte{
		{},
		{0x7e},
		{0x7e, 0x7e},
		{0xe7, 0xe7},
		{'(', ')'},
		bytes.Repeat([]byte{0x7d}, 64),
		append([]byte{0x7e}, bytes.Repeat([]byte{0x7d, 0x02}, 512)...),
		append(append([]byte{0x7e, 0x02, 0x00, 0x43, 0xff}, bytes.Repeat([]byte{0xff}, 40)...), 0x7e),
		append(append([]byte{0x7e, 0x07, 0x04, 0x00, 0x10}, make([]byte, 9)...), 0xff, 0xff, 0x01, 0x7e),
		append(append([]byte{0xe7, 0x02, 0x00, 0x00, 0x10}, bytes.Repeat([]byte{0xe6}, 30)...), 0xe7),
	}
	for _, s := range append(seeds, hostile...) {
		protocoltest.CheckRobust(t, a, m, s)
		for _, mu := range protocoltest.Mutations(s) {
			protocoltest.CheckRobust(t, a, m, mu)
		}
	}
}

// TestFrameBounds checks noise skipping, partial frames and the MaxFrame
// bound on data without a closing delimiter.
func TestFrameBounds(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Frame([]byte{0x24, 0x24, 0x7e, 0x01}, s); err == nil {
		t.Fatal("expected skip")
	} else {
		var se *protocol.SkipError
		if !errors.As(err, &se) || se.N != 2 {
			t.Fatalf("skip %v", err)
		}
	}
	if _, err := a.Frame([]byte{0x7e, 0x01, 0x02}, s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial: %v", err)
	}
	big := append([]byte{0x7e}, bytes.Repeat([]byte{0x01}, MaxFrame+10)...)
	if _, _, err := framing.Next(a, big, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	text := append([]byte{'('}, bytes.Repeat([]byte{'a'}, MaxFrame+10)...)
	if _, _, err := framing.Next(a, text, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize text: %v", err)
	}
}

// TestDecodeNeverGrowsUnbounded decodes worst-case batch frames and checks
// the output stays proportional to the input.
func TestDecodeNeverGrowsUnbounded(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	// 0x0210 batch with 1-byte length prefixes of zero-length fragments
	body := append([]byte{0x02, 0x10, 0x00, 0x00, 0x01, 0x23, 0x45, 0x67, 0x89, 0x01, 0x00, 0x01}, make([]byte, 4000)...)
	frame := escape(append(append([]byte{0x7e}, body...), 0x00, 0x7e))
	res, err := a.Decode(frame, s)
	if err == nil && res != nil && len(res.Positions) > 0 {
		t.Fatalf("zero-length fragments must fail like upstream, got %d positions", len(res.Positions))
	}
}
