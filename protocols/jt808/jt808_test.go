package jt808

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/jt808"

const (
	decoderFixture      = "upstream-Jt808ProtocolDecoderTest-testDecode.json"
	frameDecoderFixture = "upstream-Jt808FrameDecoderTest-testDecode.json"
)

// skips lists upstream extracted steps whose stimulus the fixture extractor
// cannot reproduce; each is replaced by an equivalent step in
// derived-encoder.json (reviewed).
var skips = map[string]string{
	"upstream-Jt808ProtocolEncoderTest-testEncode.json:31": "extractor drops encoder.setModelOverride(\"BSJ\"); " +
		"covered by derived-encoder.json step bsj_custom_text",
	"upstream-Jt808ProtocolEncoderTest-testEncode.json:77": "decoder.setProtocolVersion(3) is decoder state, not an option; " +
		"covered by derived-encoder.json step protocol_version_3_position_single",
	"upstream-Jt808ProtocolEncoderTest-testEncodeJimiCustom.json:95": "extractor drops encoder.setModelOverride(\"JC371\"); " +
		"covered by derived-encoder.json step jc371_custom",
}

// wireCopy writes the fixtures to a temp dir with every binary decoder-test
// vector replaced by its wire form. Upstream Jt808ProtocolDecoderTest feeds
// post-Jt808FrameDecoder (unescaped) bytes to the decoder; TrackCore's
// Decode receives the raw frame and unescapes it, so the equivalent stimulus
// is the vector escaped by Jt808FrameEncoder (exact inverse of the frame
// decoder). The frame-decoder fixture is verified by TestUpstreamFrameDecoder.
func wireCopy(t testing.TB) string {
	t.Helper()
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range files {
		base := filepath.Base(f.Path())
		if base == frameDecoderFixture {
			continue
		}
		if base == decoderFixture {
			for i := range f.Steps {
				st := &f.Steps[i]
				if st.Input == "" {
					continue
				}
				b, err := hex.DecodeString(st.Input)
				if err != nil {
					t.Fatal(err)
				}
				if b[0] == delimStandard || b[0] == delimAlternative {
					st.Input = hex.EncodeToString(escape(b))
				}
			}
		}
		out, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, base), out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-008: framing, identity, position/sensor decoding, alarms, ACKs,
// commands, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 8 {
		t.Fatalf("expected upstream and hand-written fixtures, got %d files", len(files))
	}
	protocoltest.RunFixturesWith(t, New(), wireCopy(t), protocoltest.RunOptions{Skip: skips})
}

// TestUpstreamFrameDecoder verifies Jt808FrameDecoderTest: Frame cuts the
// same frames upstream does and unescape yields upstream's frame bytes.
func TestUpstreamFrameDecoder(t *testing.T) {
	f, err := protocoltest.LoadFile(filepath.Join(fixtures, frameDecoderFixture))
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	for _, st := range f.Steps {
		in, err := hex.DecodeString(st.Input)
		if err != nil {
			t.Fatal(err)
		}
		frames, consumed, err := framing.Split(a, in, protocoltest.NewSession(a.Manifest(), "tcp"), MaxFrame)
		if err != nil || consumed != len(in) {
			t.Fatalf("line %d: consumed %d/%d err %v", st.Line, consumed, len(in), err)
		}
		if st.Expect.Frames == nil || len(frames) != len(*st.Expect.Frames) {
			t.Fatalf("line %d: frames %x", st.Line, frames)
		}
		for i, fr := range frames {
			if got := hex.EncodeToString(unescape(fr)); !strings.EqualFold(got, (*st.Expect.Frames)[i]) {
				t.Fatalf("line %d: frame %d = %s, want %s", st.Line, i, got, (*st.Expect.Frames)[i])
			}
		}
	}
}

// TestUpstreamFrameEncoder ports Jt808FrameEncoderTest.testEncode.
func TestUpstreamFrameEncoder(t *testing.T) {
	in := protocoltest.MustUnhex(t, "7e307e087d557e")
	want := protocoltest.MustUnhex(t, "7e307d02087d01557e")
	if got := escape(in); !bytes.Equal(got, want) {
		t.Fatalf("escape = %x, want %x", got, want)
	}
	if got := unescape(want); !bytes.Equal(got, in) {
		t.Fatalf("unescape = %x, want %x", got, in)
	}
}

func TestEscapeRoundTrip(t *testing.T) {
	for _, s := range []string{
		"7e0100007d7e7d7d017e",
		"e70100e6e7e63d3e3e01e7",
		"7e7e",
		"e7e7",
	} {
		b := protocoltest.MustUnhex(t, s)
		esc := escape(b)
		if n, err := frameLength(esc); err != nil || n != len(esc) {
			t.Fatalf("%s: escaped frame %x not one frame (%d, %v)", s, esc, n, err)
		}
		if got := unescape(esc); !bytes.Equal(got, b) {
			t.Fatalf("%s: round trip %x", s, got)
		}
	}
}

func TestIDs(t *testing.T) {
	if got := decodeID(protocoltest.MustUnhex(t, "013912345678")); got != "013912345678" {
		t.Fatal(got)
	}
	// packed IMEI (non-BCD) with Luhn digit
	id, err := encodeID("123456789012345", 6)
	if err != nil || hex.EncodeToString(id) != "0b3a73ce2ff2" {
		t.Fatalf("%x %v", id, err)
	}
	if got := decodeID(id); got != "123456789012347" { // luhn(12345678901234) = 7
		t.Fatal(got)
	}
	id, err = encodeID("123456789012345", 10)
	if err != nil || hex.EncodeToString(id) != "00000123456789012345" {
		t.Fatalf("%x %v", id, err)
	}
	if _, err := encodeID("12x4", 6); err == nil {
		t.Fatal("expected error for non-hex id")
	}
	if stripLeading('0', "000") != "0" || stripLeading('0', "0123") != "123" {
		t.Fatal("stripLeading")
	}
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"Jt808ProtocolDecoderTest", "Jt808FrameDecoderTest", "Jt808FrameEncoderTest",
		"Jt808ProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every upstream frame (wire form).
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), wireCopy(t))
}

// FuzzJt808 fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzJt808(f *testing.F) {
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5015 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 21 {
		t.Fatalf("commands %v", cmds)
	}
}
