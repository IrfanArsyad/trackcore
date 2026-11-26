package naviset

import (
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobustSeeds runs the robustness invariants over every fixture input
// and its malformed mutations, on fresh and identified sessions.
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
			robustIdentified(t, a, mu)
		}
	}
}

func robustIdentified(t testing.TB, a *Adapter, data []byte) {
	t.Helper()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.UniqueID = "868204005958466"
	for len(data) > 0 {
		n, err := a.Frame(data, s)
		if err != nil {
			break
		}
		if n <= 0 || n > len(data) || n > MaxFrame {
			t.Fatalf("frame %d of %d", n, len(data))
		}
		if res, derr := a.Decode(data[:n], s); derr == nil {
			if len(res.Responses) != 1 || len(res.Responses[0]) != 3 {
				t.Fatalf("reply %x", res.Responses)
			}
			if len(res.Positions) > n/17 {
				t.Fatalf("%d positions from %d bytes", len(res.Positions), n)
			}
		}
		data = data[n:]
	}
}

func TestFrameBound(t *testing.T) {
	a := New()
	// the 12-bit length can never exceed MaxFrame; upper bits are the type
	buf := make([]byte, MaxFrame+10)
	buf[0], buf[1] = 0xff, 0xff
	n, err := a.Frame(buf, nil)
	if err != nil || n != MaxFrame {
		t.Fatalf("max frame: %d %v", n, err)
	}
	if _, err := a.Frame(buf[:1], nil); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal(err)
	}
}

func TestEncoder(t *testing.T) {
	a := New()
	out, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "0102ff"}}, nil)
	if err != nil || string(out) != "\x01\x02\xff" {
		t.Fatalf("custom hex: %x %v", out, err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: "zz"}}, nil); err == nil {
		t.Fatal("bad hex accepted")
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{
		protocol.CommandKeyData: strings.Repeat("00", MaxFrame+1)}}, nil); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatal(err)
	}
}
