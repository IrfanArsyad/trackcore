package jt600

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	m := a.Manifest()
	inputs := [][]byte{
		nil, []byte("$"), []byte("("),
		append([]byte("$0123456"), 0xff, 0xff),
		append([]byte("$01234567"), 0x00, 0x00),
		[]byte("(1234567890,WLNET,5,=\x15=\x14=)"),
		[]byte("(=)"), []byte("(========)"),
		append([]byte("$"), bytes.Repeat([]byte{0x00}, 60)...),
		append([]byte("$\x80\x41\x30\x09\x78\x19\x14\x00\x34"), bytes.Repeat([]byte{0x99}, 52)...),
		bytes.Repeat([]byte("("), 5000),
	}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, m, in)
	}
}

func TestUnescape(t *testing.T) {
	got := Unescape([]byte("(a=\x15b=\x14c=\x11d=\x00e=\x7ff=)"))
	if want := "(a(b)c,d=ef"; string(got) != want {
		t.Fatalf("%q", got)
	}
}
