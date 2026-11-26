package galileo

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

// TestDecodeArbitraryIdentified decodes mutated frames on an identified
// session (exercises tag parsing past the identity checks).
func TestDecodeArbitraryIdentified(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	for _, sd := range seeds {
		for _, mu := range append(protocoltest.Mutations(sd), sd) {
			s := identified()
			res, err := a.Decode(mu, s)
			if err == nil && res != nil {
				for _, r := range res.Responses {
					if len(r) != 3 {
						t.Fatalf("unexpected response %x", r)
					}
				}
			}
		}
	}
}

func TestFrameBounds(t *testing.T) {
	a := New()
	s := identified()
	cases := []struct {
		in   []byte
		want error
		n    int
	}{
		{[]byte{0x01, 0x05, 0x00, 0x03, 0x31}, protocol.ErrNeedMore, 0},
		{[]byte{0x01, 0x01, 0x00, 0x10, 0x01, 0x00}, nil, 6},
		{[]byte{0x01, 0xff, 0xff, 0x10, 0x01, 0x00}, protocol.ErrNeedMore, 0}, // 5+0x7fff fits MaxFrame
		{[]byte{0x01, 0xff, 0xff, 0x01, 0x00, 0x1c}, protocol.ErrFrameTooLarge, 0},
		{[]byte{0x01, 0x00, 0x1f, 0x01, 0x00, 0x1c}, protocol.ErrNeedMore, 0},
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
