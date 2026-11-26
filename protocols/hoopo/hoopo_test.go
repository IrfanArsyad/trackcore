package hoopo

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/hoopo"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"HoopoProtocolDecoderTest"},
	Port:    5231,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzHoopo(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
