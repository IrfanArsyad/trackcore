package carscop

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "^", "UB05^", "*UB05123^", "*040331141830UB05123456789012345061825A2934.0133N10627.2544E000.0040331309.6200000000L99999999999^"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
