package skypatrol

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/skypatrol"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"SkypatrolProtocolDecoderTest"},
	Port:    5021,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzSkypatrol(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
