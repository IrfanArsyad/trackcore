package apel

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	inputs := [][]byte{nil, {0x0c, 0, 0, 0, 0, 0, 0, 0}, {0x83, 0, 2, 0, 0xff, 0xff, 0, 0, 0, 0},
		append([]byte{0x5c, 0x80, 0x38, 0}, bytes.Repeat([]byte{0xff}, 60)...),
		{0xff, 0xff, 0xff, 0xff}}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, a.Manifest(), in)
	}
}
