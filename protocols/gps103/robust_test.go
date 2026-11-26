package gps103

import (
	"bytes"
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

// TestRobust runs the robustness invariants on hostile inputs: truncations,
// oversize frames, binary noise and huge numeric fields.
func TestRobust(t *testing.T) {
	a := New()
	m := a.Manifest()
	inputs := [][]byte{
		nil,
		[]byte(";"),
		[]byte("imei:"),
		[]byte("imei:1;"),
		[]byte("1;"),
		[]byte("imei:123456789012345,vt99999999999,1;"),
		[]byte("imei:123456789012345,T:abc,0809231929,,F,055403.000,A,2233.1870,N,11354.3067,E,0.00,,;"),
		[]byte("imei:123456789012345,tracker,99999999999999,,F,999999.000,A,99999999999.1870,N,11354.3067,E,0.00,,;"),
		[]byte("imei:123456789012345,vr0000"),
		[]byte("imei:123456789012345,vrzz;"),
		bytes.Repeat([]byte{0xff}, 4096),
		bytes.Repeat([]byte("a"), MaxFrame+10),
		[]byte(strings.Repeat("imei:359710045559474,tracker,151030080103,,F,000101.000,A,5443.3834,N,02512.9071,E,0.00,0;", 50)),
	}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, m, in)
	}
}

// TestPhotoBounded checks that photo reassembly respects mediaBufferSize.
func TestPhotoBounded(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	s.Options = map[string]string{"mediaBufferSize": "8"}
	if _, err := a.Decode([]byte("imei:864180034124375,vt14,190116192753,,F,172750.000,A,3649.2186,N,00235.8411,W,0.00,0,,0,0,51.93%,,+22;"), s); err != nil {
		t.Fatal(err)
	}
	chunk := "imei:864180034124375,vr," + "0000" + "0000" + strings.Repeat("00", 32) + "0000;"
	if _, err := a.Decode([]byte(chunk), s); err == nil {
		t.Fatal("expected media overflow error")
	}
}
