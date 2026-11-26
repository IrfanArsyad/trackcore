package jido

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "#", "*#", "*1,99999999999,130517,160435,1820.5845,N,07833.2478,E,1,58#",
		"*1,01,A,130517,160435,1820.5845,N,07833.2478,E,99999999999,0,06,512,8,0,0,1,100,Y,0,1,1,1,ab#"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
