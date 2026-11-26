package tk103

import (
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/tk103"

var upstreamClasses = []string{"Tk103ProtocolDecoderTest", "Tk103FrameDecoderTest", "Tk103ProtocolEncoderTest"}

// alternativeFiles are the encoder tests built with
// new Tk103ProtocolEncoder(null, true) (forceAlternative), equivalent to the
// tk103.alternative attribute (option "alternative"); the extractor cannot
// express the constructor flag (reviewed).
var alternativeFiles = []string{"CustomAlternative", "GetVersionAlternative", "IdentificationAlternative",
	"PositionPeriodicAlternative", "PositionSingleAlternative", "PositionStopAlternative", "RebootDeviceAlternative",
	"SetConnectionAlternative", "SosNumberAlternative", "SosOffAlternative", "SosOnAlternative"}

func newKit() groupctest.Kit {
	k := groupctest.Kit{Dir: fixtures, SessionOptions: map[string]map[string]string{}}
	for _, n := range alternativeFiles {
		k.SessionOptions["upstream-Tk103ProtocolEncoderTest-testEncode"+n+".json"] = map[string]string{"alternative": "true"}
	}
	return k
}

func TestFixtures(t *testing.T) { newKit().Run(t, New()) }

func TestAlternativeFilesExist(t *testing.T) {
	files := newKit().Load(t)
	n := 0
	for _, f := range files {
		if f.Session.Options["alternative"] == "true" && strings.Contains(f.Path(), "Alternative") {
			n++
		}
	}
	if n != len(alternativeFiles) {
		t.Fatalf("alternative fixtures %d, expected %d", n, len(alternativeFiles))
	}
}

func TestUpstreamInSync(t *testing.T) {
	for _, class := range upstreamClasses {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), newKit().ReviewedCopy(t))
}

// FuzzTk103 fuzzes Frame/Decode. Byte-by-byte framing equivalence is not
// asserted: like upstream, more than 1024 buffered bytes without a frame end
// are discarded, so framing legitimately depends on arrival.
func FuzzTk103(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5002 {
		t.Fatalf("manifest %+v", m)
	}
	if got := r.SupportedCommands(ID); len(got) != len(commands) {
		t.Fatalf("commands %v", got)
	}
}
