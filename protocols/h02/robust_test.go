package h02

import (
	"bytes"
	"testing"

	"trackcore/protocols/internal/groupc/groupctest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{
		nil, []byte("*"), []byte("#"), []byte("$"), []byte("X"),
		[]byte("*HQ#"), []byte("*,#"), []byte("*,,#"), []byte("*HQ,1,NBR,#"),
		[]byte("*HQ,1,V3,010203,4600,2,a,b,c,0000,0,X,010101,FFFFFFFF#"),
		[]byte("*hq,123456789012345,VP1,V,1,2,1Y2#"),
		[]byte("*HQ,1,V1,010203,A,-1-1.1,N,-2-2.2,E,1,1,010101,FFFFFFFF,1,2,3.0,4,5,6#"),
		append([]byte("$"), bytes.Repeat([]byte{0xff}, 44)...),
		append([]byte("$"), bytes.Repeat([]byte{0x99}, 41)...),
		bytes.Repeat([]byte("*"), MaxFrame+5),
		bytes.Repeat([]byte{0x00, 0x24}, 3000),
	}
	for _, in := range inputs {
		groupctest.CheckRobustArrival(t, a, in)
	}
}
