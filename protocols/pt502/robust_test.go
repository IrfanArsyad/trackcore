package pt502

import (
	"bytes"
	"testing"

	"trackcore/protocols/internal/groupc/groupctest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{
		nil, []byte("\r\n"), []byte(","), []byte("$PHD,"), []byte("$PHO,\r\n"),
		[]byte("$PHO99999999999-1,1\r\n"),
		[]byte("$PHO2000000000-1,1\r\n"),
		append([]byte{0xbf, 0xfb, 0x00, 0x05, 0x00}, []byte("$PHD0,1,\r\n")...),
		append([]byte{0xbf, 0xfb, 0x00, 0xff, 0xff}, []byte("$PHD0,1,x")...),
		append([]byte{0xbf, 0xfb, 0x00, 0x00, 0x00}, []byte("\r\nabcdefghij")...),
		bytes.Repeat([]byte{0xbf}, 100),
		bytes.Repeat([]byte("$POS,1,"), 6000),
	}
	for _, in := range inputs {
		groupctest.CheckRobustArrival(t, a, in)
	}
}

// TestPhotoBounded checks that an announced photo larger than the media
// bound is rejected before allocation.
func TestPhotoBounded(t *testing.T) {
	a := New()
	s := groupctest.NewTestSession(a.Manifest())
	s.Options = map[string]string{"mediaBufferSize": "16"}
	if _, err := a.Decode([]byte("$PHO100-1,1156802639,022125.000,A,0707.0014,N,07307.3725,W,0.0,0.1,110418,,,A/00000,00000/0,0,0,0/500//fd4//"), s); err == nil {
		t.Fatal("expected bound error")
	}
}
