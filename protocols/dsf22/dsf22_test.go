package dsf22

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/dsf22"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"Dsf22ProtocolDecoderTest", "Dsf22FrameDecoderTest"},
	Port:    5236,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzDsf22(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
