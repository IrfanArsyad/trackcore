package jido

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/jido"

// Upstream decoder vectors are CharacterDelimiterFrameDecoder output ('#'
// stripped), so they are not complete stream frames.
var suite = groupctest.Suite{
	New:       func() protocol.Adapter { return New() },
	Kit:       groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !framer.Terminated(in) }},
	Classes:   []string{"JidoProtocolDecoderTest"},
	Port:      5237,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), '#') },
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzJido(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
