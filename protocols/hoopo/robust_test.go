package hoopo

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "{", `{"deviceId":1}`, `{"deviceId":"1","eventData":{}}`, `{"deviceId":"1","eventData":1}`,
		`{"deviceId":"1","eventTime":"x","eventData":{"latitude":1}}`} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
