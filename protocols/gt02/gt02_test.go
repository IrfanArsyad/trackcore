package gt02

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/gt02"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"Gt02ProtocolDecoderTest"},
	Port:    5022,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzGt02(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
