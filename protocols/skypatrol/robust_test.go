package skypatrol

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{nil, {0}, {0, 5, 2, 0x10, 4}, {0, 5, 2, 0x10, 4, 0xff, 0xff, 0xff, 0xff},
		append([]byte{0, 5, 2, 0x10, 4, 0x1f, 0xff, 0xff, 0xff}, bytes.Repeat([]byte{0xff}, 40)...)}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, a.Manifest(), in)
	}
}
