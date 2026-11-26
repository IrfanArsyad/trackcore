package progress

import (
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustMutations runs the SDK robustness invariants (framing bounds,
// byte-by-byte equivalence, decode without panics) over every fixture seed
// and its mutations, on fresh and identified sessions.
func TestRobustMutations(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	m := a.Manifest()
	for _, sd := range seeds {
		inputs := append([][]byte{sd}, protocoltest.Mutations(sd)...)
		for _, in := range inputs {
			protocoltest.CheckRobust(t, a, m, in)
			s := protocoltest.NewSession(m, "tcp")
			s.UniqueID = "250016382851555"
			for i := 0; i <= len(in); i++ { // every truncation on an identified session
				res, err := a.Decode(in[:i], s)
				if err == nil && res != nil && len(res.Positions) > len(in) {
					t.Fatalf("unbounded positions")
				}
			}
		}
	}
}

func TestOversizeRejectedBeforeAllocation(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Frame([]byte{0x0a, 0x00, 0xff, 0xff}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("declared 65535: %v", err)
	}
	if _, _, err := framing.Next(a, []byte{0x0a, 0x00, 0xf9, 0x03}, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("declared 1017+8: %v", err)
	}
}

func TestEncoderBounded(t *testing.T) {
	a := New()
	cmd := protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{
		protocol.CommandKeyData: strings.Repeat("00", MaxFrame+1)}}
	if _, err := a.Encode(cmd, protocoltest.NewSession(a.Manifest(), "tcp")); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize command: %v", err)
	}
}
