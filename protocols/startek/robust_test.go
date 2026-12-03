package startek

import (
	"bytes"
	"testing"

	"trackcore/protocols/internal/groupc/groupctest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range [][]byte{
		nil, []byte("&&"), []byte("&&A0,1234567"), []byte("&&Axx,123456789"), []byte("&&A-99,12345678"),
		[]byte("&&A99999999,1234567890"), []byte("&&A9,1,000,\r\n"),
		[]byte("&&:23,860262050015424,129,OKA2\r\n&&:23,8602620500"),
		[]byte("&&A60,1,710,T1,1\r\nT2,x\r\n00\r\n"),
		[]byte("&&A90,1,000,0,,240104160016,A,1.0,1.0,1,0.8,0,0,0,0,1|1|1|FFFFFFFFFF,1,0,0,0,0|0,1,0Z|1,,00\r\n"),
		bytes.Repeat([]byte("&"), 100),
	} {
		groupctest.CheckRobustArrival(t, a, in)
	}
}
