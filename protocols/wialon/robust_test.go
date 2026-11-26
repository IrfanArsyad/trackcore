package wialon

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
		protocoltest.CheckRobust(t, a, m, append(append([]byte(nil), s...), '\r', '\n'))
		for _, mu := range protocoltest.Mutations(s) {
			protocoltest.CheckRobust(t, a, m, mu)
		}
	}
}

// TestOversizeLine: a line without delimiter beyond the upstream 32 KiB
// bound is rejected before buffering more (ErrFrameTooLarge).
func TestOversizeLine(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	big := bytes.Repeat([]byte("A"), MaxFrame+10)
	if _, _, err := framing.Next(a, big, s, 0); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected too large, got %v", err)
	}
	ok := append(bytes.Repeat([]byte("A"), 32*1024), '\r', '\n')
	if n, _, err := framing.Next(a, ok, s, 0); err != nil || n != len(ok) {
		t.Fatalf("32 KiB line must frame: n=%d err=%v", n, err)
	}
	if _, err := a.Frame([]byte("#P#"), s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial line: %v", err)
	}
}

// TestArbitraryInput decodes hostile lines on identified and unidentified
// sessions over both transports without panicking.
func TestArbitraryInput(t *testing.T) {
	a := New()
	inputs := []string{
		"#", "##", "###", "#L#", "#L#;", "#L#;;;", "#L#.;", "#B#", "#B#|||", "#D#;;;;;;;;;;;;;;;;;;;;",
		"#D#NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;;NA;mcc:1:1e400,mnc:1:NaN,lac:1:-1e30,cell_id:1:9e30",
		"#D#NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;;NA;accuracy:3:true",
		"#D#NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;NA;;NA;temp:3:x",
		"#D#991399;256199;99999.9;N;999999.9;E;1;2;3;99999999999",
		"#B#" + strings.Repeat("270413;205601;5544.6025;N;03739.6834;E;1;2;3;4|", 200),
		"#M#" + strings.Repeat("\xff", 100),
	}
	for _, tr := range []string{"tcp", "udp"} {
		for _, id := range []string{"", "123"} {
			for _, in := range inputs {
				s := protocoltest.NewSession(a.Manifest(), tr)
				s.UniqueID = id
				for _, opt := range []string{"false", "true"} {
					s.Options = map[string]string{"utf8": opt}
					res, err := a.Decode([]byte(in), s)
					if err == nil && res != nil && len(res.Positions) > 201 {
						t.Fatalf("unbounded positions for %q", in)
					}
				}
			}
		}
	}
}
