package teratrack

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "{}", `{"MDeviceID":"1","IMEI":"2"}`, `{"MDeviceID":"1","IMEI":"2","DateTime":"2022-03-09 10:56:01","Latitude":"x"}`,
		`{"MDeviceID":1}`} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
