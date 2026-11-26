package apel

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/apel"

// ApelProtocolDecoderTest has no active vectors; Classes is empty and the
// derived fixtures carry the commented-out upstream frames.
var suite = groupctest.Suite{
	New:  func() protocol.Adapter { return New() },
	Kit:  groupctest.Kit{Dir: fixtures},
	Port: 5041,
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzApel(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
