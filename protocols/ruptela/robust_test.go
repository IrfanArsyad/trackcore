package ruptela

import (
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants (no panic, bounded frames
// and responses, incremental framing equivalence) over every fixture input
// and its mutations without the fuzz engine.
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

// TestDecodeArbitrary decodes mutated frames directly
// (exercises record parsing of arbitrary frames).
func TestDecodeArbitrary(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	for _, sd := range seeds {
		for _, mu := range append(protocoltest.Mutations(sd), sd) {
			s := protocoltest.NewSession(a.Manifest(), "tcp")
			res, err := a.Decode(mu, s)
			if err == nil && res != nil {
				for _, r := range res.Responses {
					if len(r) > MaxFrame {
						t.Fatalf("unexpected response %x", r)
					}
				}
			}
		}
	}
}

func TestFrameBounds(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	cases := []struct {
		in   []byte
		want error
		n    int
	}{
		{[]byte{0x00}, protocol.ErrNeedMore, 0},
		{[]byte{0x00, 0x09, 1, 2}, protocol.ErrNeedMore, 0},
		{[]byte{0x00, 0x01, 1, 2, 3}, nil, 5},
		{[]byte{0x03, 0xfc}, protocol.ErrNeedMore, 0}, // 1024-byte frame allowed
		{[]byte{0x03, 0xfd}, protocol.ErrFrameTooLarge, 0},
		{[]byte{0xff, 0xff}, protocol.ErrFrameTooLarge, 0},
	}
	for i, c := range cases {
		n, err := a.Frame(c.in, s)
		if c.want == nil {
			if err != nil || n != c.n {
				t.Fatalf("case %d: %d %v", i, n, err)
			}
			continue
		}
		if !errors.Is(err, c.want) {
			t.Fatalf("case %d: got %v want %v", i, err, c.want)
		}
	}
}
