package suntech

import (
	"bytes"
	"encoding/hex"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupb/groupbtest"
)

const fixtures = "../../tests/fixtures/protocols/suntech"

// skips lists reviewed upstream vectors that are not run.
var skips = map[string]string{
	"upstream-SuntechProtocolDecoderTest-testDecodeCrash.json:298": "upstream test is @Disabled: the 178-byte vector " +
		"is one chunk of a 2454-byte crash report and cannot yield the asserted position (see derived-crash.json)",
}

func stepBytes(st *protocoltest.Step) []byte {
	if st.Text != "" {
		b := make([]byte, 0, len(st.Text))
		for _, r := range st.Text {
			b = append(b, byte(r))
		}
		return b
	}
	b, _ := hex.DecodeString(st.Input)
	return b
}

// isText reports whether a frame takes the text path of SuntechFrameDecoder.
func isText(b []byte) bool {
	return len(b) >= 2 && b[0] != 0x02 && b[1] != 0
}

func isDecodeStep(st *protocoltest.Step) bool {
	return (st.Mode == "" || st.Mode == "decode") && st.Command == nil && st.HTTP == nil
}

// unframed disables the frame check for upstream text vectors (upstream
// decoder tests pass them without the CR delimiter the frame decoder strips)
// and appends the stripped CR to expected text frames of frame-mode steps
// (Adapter.Frame keeps the delimiter; Decode strips it).
func unframed(f *protocoltest.File, st *protocoltest.Step) {
	if f.Provenance.Kind != protocoltest.KindUpstreamTest {
		return
	}
	if st.Mode == "frame" && st.Expect.Frames != nil {
		frames := append([]string(nil), *st.Expect.Frames...)
		for i, fr := range frames {
			if b, err := hex.DecodeString(fr); err == nil && isText(b) {
				frames[i] = fr + "0d"
			}
		}
		st.Expect.Frames = &frames
		return
	}
	if isDecodeStep(st) && isText(stepBytes(st)) {
		groupbtest.NoFrameCheck(f, st)
	}
}

// innerCR reports a CR not followed by LF before the end: upstream framing
// would split such a vector into two frames.
func innerCR(b []byte) bool {
	for i := 0; i+1 < len(b); i++ {
		if b[i] == '\r' && b[i+1] != '\n' {
			return true
		}
	}
	return false
}

// framedCopy appends the CR delimiter to upstream text decode vectors so
// Frame/Decode parity is checked like the gateway feeds them. Vetoed:
// vectors with an inner bare CR (upstream frames them as two messages),
// crash reports (binary payload), and with strictArrival also vectors with
// an inner CR LF (byte-by-byte arrival cuts at that CR exactly like the
// upstream frame decoder, so they are not arrival-independent).
func framedCopy(t *testing.T, strictArrival bool) string {
	return groupbtest.Rewrite(t, fixtures, func(f *protocoltest.File, st *protocoltest.Step) {
		if f.Provenance.Kind != protocoltest.KindUpstreamTest {
			return
		}
		if st.Mode == "frame" || !isDecodeStep(st) {
			unframed(f, st)
			return
		}
		b := stepBytes(st)
		if !isText(b) {
			return
		}
		if innerCR(b) || bytes.HasPrefix(b, []byte("CRR;")) ||
			(strictArrival && bytes.Contains(b, []byte("\r\n"))) {
			off := false
			st.FrameCheck = &off
			return
		}
		st.Text = ""
		st.Input = hex.EncodeToString(append(b, '\r'))
		on := true
		st.FrameCheck = &on
	})
}

// TestFixtures runs every upstream-extracted, derived and synthetic fixture
// exactly as upstream feeds them.
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), groupbtest.Rewrite(t, fixtures, unframed), protocoltest.RunOptions{Skip: skips})
}

// TestFramedFixtures runs the upstream text vectors with their CR delimiter
// through the frame check (Frame consumes exactly the vector).
func TestFramedFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), framedCopy(t, false), protocoltest.RunOptions{Skip: skips})
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every framed upstream vector.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), framedCopy(t, true))
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"SuntechProtocolDecoderTest", "SuntechFrameDecoderTest", "SuntechProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// FuzzSuntech fuzzes Frame/Decode with the fixture corpus as seeds. The
// byte-by-byte equivalence check is disabled: upstream SuntechFrameDecoder
// ends a frame at a CR that is the last buffered byte even when a LF (UEX
// serial data CR LF) follows in the next segment, so framing legitimately
// depends on arrival. Bounds, panics and decode robustness are still checked.
func FuzzSuntech(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5011 || !got.HasTransport("tcp") {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 8 {
		t.Fatalf("commands %v", cmds)
	}
}
