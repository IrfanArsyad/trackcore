package tk103

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc/groupctest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{
		nil, []byte("("), []byte("()"), []byte("(0)"),
		[]byte("(123456789012BS50zz)"),
		[]byte("(123456789012BS5000)"),
		[]byte("(123456789012BS5190:zz)"),
		[]byte("(123456789012BS5196:01)"),
		[]byte("(123456789012BP00,{1,2}\n,01000000)"),
		[]byte("(027028258309BQ81,ALARM,1,164,151101A2238.5237N11349.4571E0.7031241010.0000,00000000)"),
		[]byte("(358511020000026,DW5B,310,6,29876,30393,2,00:11:22:33:44:55*-5*1,151117,163722)"),
		[]byte("(123456789012ZC03,191117,234421,$no end"),
		[]byte("(" + strings.Repeat("$)", 600) + ")"),
		bytes.Repeat([]byte("("), 3000),
		bytes.Repeat([]byte{0x00, 0xff}, 2000),
	}
	for _, in := range inputs {
		groupctest.CheckRobustArrival(t, a, in)
	}
}

// TestDiscardWithoutFrameEnd checks the 1024-byte discard of data without
// a frame end (Tk103FrameDecoder).
func TestDiscardWithoutFrameEnd(t *testing.T) {
	a := New()
	buf := append([]byte("("), bytes.Repeat([]byte("x"), 1100)...)
	buf = append(buf, []byte("(123")...)
	_, err := a.Frame(buf, nil)
	var se *protocol.SkipError
	if !errors.As(err, &se) || se.N != 1101 {
		t.Fatalf("expected skip to next '(', got %v", err)
	}
	if _, err := a.Frame(bytes.Repeat([]byte("x"), 10), nil); !errors.As(err, &se) || se.N != 10 {
		t.Fatalf("expected clear, got %v", err)
	}
}
