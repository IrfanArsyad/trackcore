package aplicom

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

func baseName(p string) string { return filepath.Base(p) }

func itoa(i int) string { return strconv.Itoa(i) }

func writeFixture(t *testing.T, dir string, f *protocoltest.File) {
	t.Helper()
	b, err := protocoltest.Encode(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, baseName(f.Path())), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRobustSeeds runs the robustness invariants (no panic, bounded frames
// and responses, incremental framing equivalence) over every fixture input
// and its malformed mutations, with and without the CAN option.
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
			sess := protocoltest.NewSession(m, "tcp")
			sess.Options = map[string]string{"can": "true"}
			_, _ = a.Decode(mu, sess)
		}
	}
}

// TestCanOptionDecodesEvent119 decodes the upstream event-119 vector with
// the CAN option on (upstream tests run with it off): the CAN block must be
// parsed or rejected without panicking.
func TestCanOptionDecodesEvent119(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	for _, s := range seeds {
		sess := protocoltest.NewSession(a.Manifest(), "tcp")
		sess.Options = map[string]string{"can": "true"}
		res, err := a.Decode(s, sess)
		if err != nil && !errors.Is(err, protocol.ErrInvalidFrame) {
			t.Fatalf("unexpected error class %v", err)
		}
		_ = res
	}
}

// TestOversizeRejectedBeforeAllocation: a declared length beyond the
// gateway bound is reported as ErrFrameTooLarge once that much is buffered.
func TestOversizeRejectedBeforeAllocation(t *testing.T) {
	a := New()
	hdr := []byte{'D', 0x02, 0x01, 0x46, 0xb7, 0xff, 0xff, 0, 0, 0, 0}
	buf := append(hdr, make([]byte, 1024)...)
	if _, _, err := framing.Next(a, buf, nil, 1024); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
	if _, err := a.Frame(hdr, nil); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial frame: %v", err)
	}
}

// TestAliveDigitsSkipped mirrors the upstream frame decoder skipping the
// decimal "alive" message.
func TestAliveDigitsSkipped(t *testing.T) {
	_, err := New().Frame([]byte("357300"), nil)
	var se *protocol.SkipError
	if !errors.As(err, &se) || se.N != 6 {
		t.Fatalf("expected skip 6, got %v", err)
	}
}

func TestJavaDouble(t *testing.T) {
	for v, want := range map[float64]string{0: "0.0", 12.5: "12.5", 1: "1.0", 0.001: "0.001", 1e7: "1.0E7", 0.0001: "1.0E-4", 65.535: "65.535"} {
		if got := javaDouble(v); got != want {
			t.Errorf("javaDouble(%v)=%s want %s", v, got, want)
		}
	}
}

func TestEncodeCustomHex(t *testing.T) {
	a := New()
	out, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": "0a0b"}}, nil)
	if err != nil || len(out) != 2 || out[0] != 0x0a {
		t.Fatalf("custom: %x %v", out, err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": "zz"}}, nil); err == nil {
		t.Fatal("bad hex must fail")
	}
}
