package envotech

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "#", "$#", "$80SLM,FFFFFFFFFF,F,AB0010,130410155921,431750216,000040,0000,,00000000,'13041015592110476673N10111459E001281*2A#"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
