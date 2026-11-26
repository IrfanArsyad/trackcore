package h02

import (
	"testing"
	"time"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/h02"

var upstreamClasses = []string{"H02ProtocolDecoderTest", "H02FrameDecoderTest", "H02ProtocolEncoderTest"}

// encoderTime is the upstream H02ProtocolEncoderTest clock (01:02:03 today).
var encoderTime = time.Date(2026, 6, 1, 1, 2, 3, 0, time.UTC)

func newKit() groupctest.Kit {
	k := groupctest.Kit{
		Dir: fixtures,
		// Binary '$' vectors: the frame length is per-connection state of
		// H02FrameDecoder (first '$' frame or option messageLength), covered
		// by the frame decoder tests; 42/46/48-byte decoder vectors are not
		// produced by the frame decoder at all. Text vectors ending in CR/LF:
		// the frame decoder ends the frame at "#" and discards the CR/LF.
		Unframed: func(in []byte) bool {
			return len(in) > 0 && (in[0] == 0x24 || in[len(in)-1] == 0x0a || in[len(in)-1] == 0x0d)
		},
		AdapterFor: map[string]any{},
	}
	for _, n := range []string{"AlarmArm", "AlarmDisarm", "EngineResume", "EngineStop", "PositionPeriodic"} {
		k.AdapterFor["upstream-H02ProtocolEncoderTest-test"+n+"Encode.json"] = NewWithEncoderTime(encoderTime)
	}
	return k
}

func TestFixtures(t *testing.T) { newKit().Run(t, New()) }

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

// FuzzH02 fuzzes Frame/Decode. Byte-by-byte framing equivalence is not
// asserted: like upstream, the binary frame length is fixed by the number of
// bytes buffered when the first '$' frame is seen.
func FuzzH02(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5013 || !m.HasTransport("udp") {
		t.Fatalf("manifest %+v", m)
	}
	if got := r.SupportedCommands(ID); len(got) != len(commands) {
		t.Fatalf("commands %v", got)
	}
}
