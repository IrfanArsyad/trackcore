package b2316

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "{}", `{"imei":"1"}`, `{"imei":"1","data":[1]}`, `{"imei":"1","data":[{}]}`,
		`{"imei":"1","data":[{"tm":1,"gp":"1"}]}`, `{"imei":"1","data":[{"tm":1,"wi":"a"}]}`, `{"imei":"1","data":[{"tm":1e30,"ci":"1,2,3"}]}`,
		`{"imei":"1","data":[{"tm":1,"wi":",1;"}]}`} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
