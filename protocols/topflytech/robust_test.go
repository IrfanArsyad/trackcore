package topflytech

import (
	"bytes"
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

// TestRobust runs the robustness invariants on hostile inputs: truncations,
// oversize frames, binary noise, pathological regex input and huge numbers.
func TestRobust(t *testing.T) {
	a := New()
	m := a.Manifest()
	inputs := [][]byte{
		nil,
		[]byte(")"),
		[]byte("("),
		[]byte("(1)"),
		[]byte("(" + strings.Repeat("9", 1000) + ")"),
		[]byte("(1" + strings.Repeat("0130531152205A", 70) + ")"),
		[]byte("(99999999999999999999999999999130531152205A0706.1395S11024.0965E999.9999999999999999999.9)"),
		bytes.Repeat([]byte{0xff}, 4096),
		bytes.Repeat([]byte("a"), MaxFrame+10),
		[]byte(strings.Repeat("(880316890094910130531152205A0706.1395S11024.0965E000.0251.25)", 20)),
	}
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range seeds {
		inputs = append(inputs, s)
		inputs = append(inputs, protocoltest.Mutations(s)...)
	}
	for _, in := range inputs {
		protocoltest.CheckRobust(t, a, m, in)
	}
}
