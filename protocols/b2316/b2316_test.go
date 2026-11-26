package b2316

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/b2316"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"B2316ProtocolDecoderTest"},
	Port:    5230,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzB2316(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

func TestMac(t *testing.T) {
	for in, want := range map[string]string{"101331c17f4f": "10:13:31:c1:7f:4f", "abc": "ab:", "": ""} {
		if got := macOf(in); got != want {
			t.Fatalf("%q: %q", in, got)
		}
	}
}
