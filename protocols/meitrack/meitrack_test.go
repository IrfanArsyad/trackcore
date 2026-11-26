package meitrack

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupb/groupbtest"
)

const fixtures = "../../tests/fixtures/protocols/meitrack"

// TestFixtures runs every upstream, derived and synthetic fixture exactly as
// upstream feeds the decoder (vectors without the trailing CRLF that the
// declared frame length covers, so the frame check is disabled here and
// covered by TestFramedFixtures).
func TestFixtures(t *testing.T) {
	protocoltest.RunFixtures(t, New(), groupbtest.Rewrite(t, fixtures, groupbtest.NoFrameCheck))
}

// framedExempt lists upstream vectors that are not a single complete frame
// even with CRLF appended (reviewed): their declared length disagrees with
// the vector, so they only run in TestFixtures.
var framedExempt = map[int]string{
	54:  "D82 vector declares 28 bytes after the comma, 27 present with CRLF",
	99:  "D00 photo chunk truncated in the upstream test (declares 1086 bytes, 1026 present)",
	147: "14-digit IMEI vector declares 158 bytes, 157 present with CRLF",
	159: "vector declares 141 bytes, fewer present with CRLF",
	171: "altitude edited to -7 in the upstream test without updating the declared length 138",
}

// TestFramedFixtures re-runs the upstream decoder vectors as the gateway
// delivers them (CRLF appended where missing; Frame must consume exactly
// the frame) and checks coalesced/byte-by-byte/random-chunk reassembly.
func TestFramedFixtures(t *testing.T) {
	skip := func(f *protocoltest.File, st *protocoltest.Step) bool {
		_, ok := framedExempt[st.Line]
		return ok && f.Provenance.Method == "testDecode" && f.Provenance.Source == decoderTestSource
	}
	dir := groupbtest.Rewrite(t, fixtures, groupbtest.AppendDelimiter("\r\n", skip))
	protocoltest.RunFixtures(t, New(), dir)
	protocoltest.FramingInvariants(t, New(), dir)
}

const decoderTestSource = "src/test/java/org/traccar/protocol/MeitrackProtocolDecoderTest.java"

func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"MeitrackProtocolDecoderTest", "MeitrackFrameDecoderTest", "MeitrackProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

func FuzzMeitrack(f *testing.F) {
	protocoltest.FuzzAdapter(f, New(), fixtures)
}

func TestManifestRegisters(t *testing.T) {
	m := New().Manifest()
	if err := registry.Validate(m, true, false); err != nil {
		t.Fatal(err)
	}
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	got, ok := r.Manifest(ID)
	if !ok || got.Status != "implemented" || got.DefaultPort != 5020 || !got.HasTransport("udp") {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 8 {
		t.Fatalf("commands %v", cmds)
	}
}
