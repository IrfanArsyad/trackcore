package flexapi

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/flexapi"

// Upstream decoder vectors are LineBasedFrameDecoder output (line break
// stripped), so they are not complete stream frames.
var suite = groupctest.Suite{
	New:       func() protocol.Adapter { return New() },
	Kit:       groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !framer.Terminated(in) }},
	Classes:   []string{"FlexApiProtocolDecoderTest"},
	Port:      5235,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), '\r', '\n') },
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzFlexApi(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
