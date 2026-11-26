package stb

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/stb"

var suite = groupctest.Suite{
	New:     func() protocol.Adapter { return New() },
	Kit:     groupctest.Kit{Dir: fixtures},
	Classes: []string{"StbProtocolDecoderTest"},
	Port:    5229,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzStb(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
