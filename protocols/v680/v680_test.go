package v680

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/v680"

// Upstream decoder vectors are CharacterDelimiterFrameDecoder output ("##"
// stripped), so they are not complete stream frames.
var suite = groupctest.Suite{
	New: func() protocol.Adapter { return New() },
	Kit: groupctest.Kit{Dir: fixtures,
		Unframed: func(in []byte) bool { return !framer.Terminated(in) || bytes.Contains(in, []byte("##")) },
		// vectors with an empty user field contain "##" and are split by the
		// upstream TCP frame decoder too (only UDP carries them intact)
		StreamExempt: func(in []byte) bool { return bytes.Contains(in, []byte("##")) }},
	Classes:   []string{"V680ProtocolDecoderTest"},
	Port:      5016,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), "##"...) },
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzV680(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
