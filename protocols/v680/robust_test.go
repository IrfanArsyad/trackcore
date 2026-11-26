package v680

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "##", "#", "#1234567890123456##", "#1#2#3#4#5#6#7#1.1,E,2.2,N,3.3,4#000000#000000##",
		"#1##1#0000#AUT#1##99999999999.1,E,1.1,N,1.1,1#111111#111111##"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
