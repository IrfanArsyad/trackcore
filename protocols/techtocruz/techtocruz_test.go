package techtocruz

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/techtocruz"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"TechtoCruzProtocolDecoderTest", "TechtoCruzFrameDecoderTest"},
	Port:    5234,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzTechtoCruz(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
