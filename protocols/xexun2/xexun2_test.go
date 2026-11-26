package xexun2

import (
	"bytes"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/xexun2"

// skip lists reviewed fixture steps that cannot run in the generic harness.
var skip = map[string]string{
	// SDK frames are sub-slices of the stream; unescaping runs in Decode.
	// The same upstream assertion is executed by TestFrameDecoderUnescape.
	"upstream-Xexun2FrameDecoderTest-testDecode.json:16": "frame-mode output is the escaped wire frame; unescape asserted in TestFrameDecoderUnescape",
}

// TestFixtures runs every upstream-extracted, derived and synthetic fixture.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtures, protocoltest.RunOptions{Skip: skip})
}

// TestFrameDecoderUnescape is Xexun2FrameDecoderTest#testDecode: Frame
// consumes each wire frame whole and Decode's unescaping yields exactly the
// upstream frame-decoder output.
func TestFrameDecoderUnescape(t *testing.T) {
	vectors := []struct{ in, want string }{
		{"faaf0014000286147503139003400032f2b001002f4260b0d6a0008019104a3378323130333135317c323130333132303100704020308715758089502023015648643670faaf",
			"faaf0014000286147503139003400032f2b001002f4260b0d6a0008019104a3378323130333135317c323130333132303100704020308715758089502023015648643670faaf"},
		{"FAAF123456FBBF01123456FBBF02123456FAAF", "FAAF123456FAAF123456FBBF123456FAAF"},
	}
	a := New()
	for _, v := range vectors {
		in, want := binary.MustHex(v.in), binary.MustHex(v.want)
		n, err := a.Frame(in, nil)
		if err != nil || n != len(in) {
			t.Fatalf("Frame(%s) = %d, %v", v.in, n, err)
		}
		if got := unescape(in[:n]); !bytes.Equal(got, want) {
			t.Fatalf("unescape(%s) = %x, want %x", v.in, got, want)
		}
	}
}

// TestFrameEncoderEscape is Xexun2FrameEncoderTest#testEncode.
func TestFrameEncoderEscape(t *testing.T) {
	in := binary.MustHex("FAAF123456FAAF123456FBBF123456FAAF")
	want := binary.MustHex("FAAF123456FBBF01123456FBBF02123456FAAF")
	if got := escape(in); !bytes.Equal(got, want) {
		t.Fatalf("escape = %x, want %x", got, want)
	}
	if got := unescape(escape(in)); !bytes.Equal(got, in) {
		t.Fatalf("round trip = %x", got)
	}
}

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR). The
// encoder test classes produce no extractable fixtures (see derived-encoder.json
// and the escape unit tests above).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"Xexun2ProtocolDecoderTest", "Xexun2FrameDecoderTest", "Xexun2FrameEncoderTest", "Xexun2ProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture frame.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), fixtures)
}

// FuzzXexun2 fuzzes Frame/Decode with the fixture corpus as seeds. Framing
// is prefix-monotone (first flag after the start flag), so the strict
// incremental-equivalence check is kept.
func FuzzXexun2(f *testing.F) {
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
	if !ok || got.Status != protocol.StatusImplemented || got.DefaultPort != 5233 || !got.HasTransport(protocol.TCP) {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 4 {
		t.Fatalf("commands %v", cmds)
	}
}
