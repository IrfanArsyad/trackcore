package bce

import (
	"bytes"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
)

// TestRobust runs the robustness invariants on hostile inputs: truncations,
// bit flips, oversize lengths, mask chains and noise.
func TestRobust(t *testing.T) {
	a := New()
	m := a.Manifest()
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	inputs := [][]byte{
		nil,
		[]byte("#BCE#\r\n"),
		[]byte("#BCE#"),
		protocoltest.MustUnhex(t, "18ed450cf3140300ffffa507"),
		protocoltest.MustUnhex(t, "18ed450cf31403000200a507"),
		// endless mask chain inside a struct
		append(protocoltest.MustUnhex(t, "18ed450cf3140300"+"4000"+"a501"+"3c"+"07000000"), bytes.Repeat([]byte{0xff, 0xff}, 40)...),
		bytes.Repeat([]byte{0xff}, 4096),
		bytes.Repeat([]byte{0x00}, 4096),
	}
	for _, s := range seeds {
		inputs = append(inputs, s)
		inputs = append(inputs, protocoltest.Mutations(s)...)
	}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, m, in)
	}
}

// TestFrameBounded checks that a declared block chain beyond MaxFrame is
// rejected before buffering it.
func TestFrameBounded(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	buf := protocoltest.MustUnhex(t, "18ed450cf3140300ffffa50700")
	if _, err := a.Frame(buf, s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("one max block must be awaited: %v", err)
	}
	// a second max-size block (checksum mismatch after the first) exceeds the bound
	big := make([]byte, 8+2+0xffff+1+2+3)
	copy(big, buf)
	big[8+2+0xffff] = sum8(big[:8+2+0xffff]) + 1
	big[8+2+0xffff+1], big[8+2+0xffff+2] = 0xff, 0xff
	if _, err := a.Frame(big, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}

// TestHandshakeOnlyOnce checks that the preamble is consumed only at the
// start of a connection and that a connection without it is framed as data.
func TestHandshakeOnlyOnce(t *testing.T) {
	a := New()
	m := a.Manifest()
	frame := protocoltest.MustUnhex(t, "18ed450cf31403000200a5070e")

	s := protocoltest.NewSession(m, "tcp")
	if _, err := a.Frame([]byte("#BC"), s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("partial handshake: %v", err)
	}
	_, err := a.Frame(append([]byte("#BCE#\r\n"), frame...), s)
	var se *protocol.SkipError
	if !errors.As(err, &se) || se.N != 7 {
		t.Fatalf("handshake skip: %v", err)
	}
	if n, err := a.Frame(frame, s); err != nil || n != len(frame) {
		t.Fatalf("frame after handshake: %d %v", n, err)
	}
	// a second handshake later in the stream is not skipped
	if _, err := a.Frame([]byte("#BCE#\r\n"), s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("late handshake: %v", err)
	}

	s2 := protocoltest.NewSession(m, "tcp")
	if n, err := a.Frame(frame, s2); err != nil || n != len(frame) {
		t.Fatalf("frame without handshake: %d %v", n, err)
	}
}
