package stb

import (
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

func TestRobust(t *testing.T) {
	a := New()
	for _, in := range []string{"", "{", "}", "{}", "{{{{", `{"msgType":"x"}`, `{"msgType":310,"devId":"1","txnNo":"1"}`,
		`{"msgType":310,"devId":"1","txnNo":"1","attrList":[1,{"id":1}]}`, `{"msgType":1e40,"devId":"1","txnNo":"1"}`,
		`{"msgType":310,"devId":"1","txnNo":"1","attrList":[{"id":"01101001","value":"99999999999"}]}`,
		strings.Repeat("{", 70000)} {
		protocoltest.CheckRobust(t, a, a.Manifest(), []byte(in))
	}
}
