package manpower

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", ";", "simei:;", "simei:1,,,a,1,1,1,999999999999,A,9999.9999,N,99999.9999,E,9999999;"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
