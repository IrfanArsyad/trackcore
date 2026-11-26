package flexapi

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "\n", "$\n", "${}xx\n", `${"topic":"v1"}xx` + "\n", `${"topic":"v1/a/gnss/x","payload":{}}xx` + "\n",
		`${"topic":"v1/a/cellular1/x","payload":{"modem1.ts":1,"modem1.imei":"","modem1.imsi":"","modem1.iccid":"","modem1.operator":"4"}}xx` + "\n",
		`${"topic":"v1/a/io/x","payload":{"io.ts":1,"io.AI1":"x"}}xx` + "\n"} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
