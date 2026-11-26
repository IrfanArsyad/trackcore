package tr20

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "\n", "%%", "%%a,99999999999999999999\r\n", "%%a,A,000000000000,N0000.0W00000.0,9,9,X,FFFFFFFF,1\n",
		"%%a,A,250523152852,N0951.6838W08357.0221,99999999999,000,NA,00020000,108\n"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}

func TestOversizeLine(t *testing.T) {
	a := New()
	buf := make([]byte, MaxFrame+1)
	for i := range buf {
		buf[i] = 'x'
	}
	if _, err := a.Frame(buf, nil); err != protocol.ErrFrameTooLarge {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
}
