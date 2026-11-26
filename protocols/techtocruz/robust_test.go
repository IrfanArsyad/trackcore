package techtocruz

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "$$A", "$$A,", "$$Ax,", "$$A-5,abc", "$$A0,", "$$A99999999999,", "$$A2000,abc",
		"$$A120,8612345678910,211005105836,A,FLEX,KCB 947C,000.0,99999999999,-1.38047,S,36.93951,E,1648.4,243.140,21,28,12.1,3.7,0,1,0,0,0,*F6"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
