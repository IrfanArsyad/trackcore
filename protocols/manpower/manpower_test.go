package manpower

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/manpower"

// Upstream decoder vectors are CharacterDelimiterFrameDecoder output (';'
// stripped), so they are not complete stream frames.
var suite = groupctest.Suite{
	New:       func() protocol.Adapter { return New() },
	Kit:       groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !framer.Terminated(in) }},
	Classes:   []string{"ManPowerProtocolDecoderTest"},
	Port:      5042,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), ';') },
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzManPower(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
