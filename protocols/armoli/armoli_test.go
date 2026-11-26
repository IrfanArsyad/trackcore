package armoli

import (
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/armoli"

// Upstream decoder vectors are CharacterDelimiterFrameDecoder output (';'
// delimiters stripped), so they are not complete stream frames.
var suite = groupctest.Suite{
	New:       func() protocol.Adapter { return New() },
	Kit:       groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !framer.Terminated(in) }},
	Classes:   []string{"ArmoliProtocolDecoderTest"},
	Port:      5238,
	Terminate: func(b []byte) []byte { return append(append([]byte(nil), b...), ';', ';') },
}

func TestSuite(t *testing.T) { suite.Run(t) }

// FuzzArmoli fuzzes Frame/Decode. Byte-by-byte equivalence is not asserted:
// like Netty DelimiterBasedFrameDecoder, ";;" versus ";" depends on whether
// the second ";" was already buffered.
func FuzzArmoli(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}

// TestPollerMapping checks the ArmoliProtocolPoller mapping: the poll
// request accompanies the first frame and is repeated after PollInterval.
func TestPollerMapping(t *testing.T) {
	a := New()
	s := groupctest.NewTestSession(a.Manifest())
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	frame := []byte("[W869867038698074,O,1234,2657,1];;")
	count := func() int {
		res, err := a.Decode(frame, s)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, r := range res.Responses {
			if string(r) == PollRequest {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatal("first frame must carry the poll request")
	}
	now = now.Add(time.Hour)
	if count() != 0 {
		t.Fatal("no poll before the interval elapsed")
	}
	now = now.Add(PollInterval)
	if count() != 1 {
		t.Fatal("poll repeated after the interval")
	}
}
