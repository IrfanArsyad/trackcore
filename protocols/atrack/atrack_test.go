package atrack

import (
	"path/filepath"
	"strconv"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupb/groupbtest"
)

const fixtures = "../../tests/fixtures/protocols/atrack"

// noFrameCheck lists upstream decoder vectors that are not single
// AtrackFrameDecoder frames (the upstream decoder test bypasses the frame
// decoder); decoding is still asserted, only Frame(input)==len(input) is off.
var noFrameCheck = map[string]string{
	decoderTest + ":20":  "ASCII length field 419 but the vector holds 119 bytes (AtrackFrameDecoder would wait)",
	decoderTest + ":24":  "ASCII length field 146 declares 157 bytes, vector has 156",
	decoderTest + ":40":  "$INFO reply: upstream AtrackFrameDecoder parses the second CSV field (\"AX7\") as length and throws; only decodable as a UDP datagram",
	decoderTest + ":46":  "binary report with 0x0203 prefix is not a 0x40 frame (UDP datagram)",
	decoderTest + ":70":  "ASCII length field 153 but the vector holds 412 bytes",
	decoderTest + ":98":  "ASCII length field 122 but the vector holds 244 bytes",
	decoderTest + ":137": "binary frame (57 bytes) followed by 6 padding bytes",
}

const decoderTest = "upstream-AtrackProtocolDecoderTest-testDecode.json"

// TestFixtures runs every upstream-extracted and hand-written fixture.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtures, protocoltest.RunOptions{NoFrameCheck: noFrameCheck})
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"AtrackProtocolDecoderTest", "AtrackFrameDecoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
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
	if !ok || got.Status != protocol.StatusImplemented || got.DefaultPort != 5044 ||
		!got.HasTransport(protocol.TCP) || !got.HasTransport(protocol.UDP) {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != protocol.CommandCustom {
		t.Fatalf("commands %v", cmds)
	}
}

// reviewedDir applies noFrameCheck to a copy of the fixtures (used by the
// framing invariants, which read frame-check flags from the files).
func reviewedDir(t testing.TB) string {
	return groupbtest.Rewrite(t, fixtures, func(f *protocoltest.File, st *protocoltest.Step) {
		if _, ok := noFrameCheck[filepath.Base(f.Path())+":"+strconv.Itoa(st.Line)]; ok && st.Line > 0 {
			off := false
			st.FrameCheck = &off
		}
	})
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture input.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), reviewedDir(t))
}

// FuzzAtrack fuzzes Frame/Decode with the fixture corpus as seeds. The
// byte-by-byte versus whole-buffer framing equivalence is not asserted:
// upstream AtrackFrameDecoder is arrival dependent by design (an ASCII frame
// absorbs a trailing LF only when it is already buffered, and a buffer
// holding a CRLF reply followed by a CSV frame is framed by the later
// length field). Panic, bound and decode checks still run, and
// TestFramingInvariants asserts fragmentation parity for every fixture.
func FuzzAtrack(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}
