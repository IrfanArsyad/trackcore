package dsf22

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{nil, {0x46, 0x42}, {0x46, 0x42, 0, 1, 0xff}, make([]byte, 21), append([]byte{0x46, 0x42, 0, 1, 2}, make([]byte, 20)...)}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, a.Manifest(), in)
	}
}
