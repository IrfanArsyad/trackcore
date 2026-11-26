package envotech

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/envotech"

// Upstream decoder vectors are CharacterDelimiterFrameDecoder output, some
// with a trailing '#' kept; those without it are not complete stream frames.
var suite = groupctest.Suite{
	New:       func() protocol.Adapter { return New() },
	Kit:       groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !framer.Terminated(in) }},
	Classes:   []string{"EnvotechProtocolDecoderTest"},
	Port:      5240,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), '#') },
}

func TestSuite(t *testing.T) { suite.Run(t) }

func FuzzEnvotech(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }
