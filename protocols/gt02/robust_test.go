package gt02

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{nil, {0x68, 0x68}, {0x68, 0x68, 0x00, 0, 0}, {0x68, 0x68, 0xff},
		append([]byte{0x68, 0x68, 0x0f}, bytes.Repeat([]byte{0x1c}, 17)...),
		append([]byte{0x68, 0x68, 0x0f}, bytes.Repeat([]byte{0x10}, 17)...)}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, a.Manifest(), in)
	}
}
