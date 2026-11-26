package gps103

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupc"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/gps103"

var upstreamClasses = []string{"Gps103ProtocolDecoderTest", "Gps103ProtocolEncoderTest"}

// kit: upstream decoder vectors are fed to the decoder without the frame
// decoder; those lacking a trailing delimiter are not complete stream frames.
var kit = groupctest.Kit{Dir: fixtures, Unframed: func(in []byte) bool { return !groupc.EndsWithAny(in, delimiters...) }}

// TestFixtures runs every upstream-extracted and hand-written fixture.
func TestFixtures(t *testing.T) { kit.Run(t, New()) }

// TestStreamParity frames every vector (terminated with ';' when needed)
// like the gateway and checks the decoded position counts.
func TestStreamParity(t *testing.T) {
	groupctest.StreamParity(t, New(), kit, func(b []byte) []byte { return append(append([]byte(nil), b...), ';') })
}

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range upstreamClasses {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked vector.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), kit.ReviewedCopy(t))
}

// FuzzGps103 fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzGps103(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5001 {
		t.Fatalf("manifest %+v", m)
	}
	if got := r.SupportedCommands(ID); len(got) != len(commands) {
		t.Fatalf("commands %v", got)
	}
}
