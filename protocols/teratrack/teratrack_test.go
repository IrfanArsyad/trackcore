package teratrack

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/teratrack"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"TeraTrackProtocolDecoderTest"},
	Port:    5239,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzTeraTrack(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
