package pt502

import (
	"bytes"
	"encoding/hex"
	"path/filepath"
	"testing"

	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/internal/groupc/groupctest"
)

const fixtures = "../../tests/fixtures/protocols/pt502"

var upstreamClasses = []string{"Pt502ProtocolDecoderTest", "Pt502FrameDecoderTest", "Pt502ProtocolEncoderTest"}

const frameTest = "upstream-Pt502FrameDecoderTest-testDecode.json"

func newKit() groupctest.Kit {
	k := groupctest.Kit{
		Dir: fixtures,
		// Decoder vectors are Pt502FrameDecoder output (line break and
		// binary header/trailer stripped), never complete stream frames.
		Unframed: func(in []byte) bool { return len(in) == 0 || in[0] != 0xbf },
		Skip:     map[string]string{},
	}
	// Pt502FrameDecoder strips the 0xBF header and trailer; Frame only
	// delimits and Decode strips. TestFrameDecoderPayload verifies these
	// vectors through Frame+payload.
	for _, line := range []int{13, 16, 19, 25, 28, 31} {
		k.Skip[frameTest+":"+itoa(line)] = "frame payload strip happens in Decode; verified by TestFrameDecoderPayload"
	}
	return k
}

func itoa(n int) string { return string(rune('0'+n/10)) + string(rune('0'+n%10)) }

func TestFixtures(t *testing.T) { newKit().Run(t, New()) }

// TestFrameDecoderPayload checks every upstream frame decoder vector: Frame
// splits the input and payload() yields exactly the upstream frames.
func TestFrameDecoderPayload(t *testing.T) {
	checked := 0
	for _, f := range newKit().Load(t) {
		if filepath.Base(f.Path()) != frameTest {
			continue
		}
		s := protocoltest.NewSession(New().Manifest(), "tcp")
		for _, st := range f.Steps {
			in, err := hex.DecodeString(st.Input)
			if err != nil {
				t.Fatal(err)
			}
			frames, _, err := framing.Split(New(), in, s, MaxFrame)
			if err != nil {
				t.Fatalf("line %d: %v", st.Line, err)
			}
			if len(frames) != len(*st.Expect.Frames) {
				t.Fatalf("line %d: %d frames, expected %d", st.Line, len(frames), len(*st.Expect.Frames))
			}
			for i, fr := range frames {
				if got := hex.EncodeToString(payload(fr)); got != (*st.Expect.Frames)[i] {
					t.Fatalf("line %d frame %d: %s, expected %s", st.Line, i, got, (*st.Expect.Frames)[i])
				}
			}
			checked++
		}
	}
	if checked != 6 {
		t.Fatalf("checked %d frame decoder vectors", checked)
	}
}

// TestStreamParity restores the stream form of every decoder vector (line
// break, or the 0xBF header and trailer for $PHD chunks) and checks the
// decoded position counts through Frame.
func TestStreamParity(t *testing.T) {
	groupctest.StreamParity(t, New(), newKit(), func(b []byte) []byte {
		if bytes.HasPrefix(b, []byte("$PHD")) {
			n := len(b) + binaryHeader + 2
			out := []byte{0xbf, 0xfb, 0x00, byte(n), byte(n >> 8)}
			return append(append(out, b...), '\r', '\n')
		}
		return append(append([]byte(nil), b...), '\r', '\n')
	})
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

// FuzzPt502 fuzzes Frame/Decode. Byte-by-byte equivalence is not asserted:
// like upstream, a text frame ends at the first buffered '\r', or at '\n'
// when no '\r' is buffered yet.
func FuzzPt502(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5017 {
		t.Fatalf("manifest %+v", m)
	}
	if got := r.SupportedCommands(ID); len(got) != len(commands) {
		t.Fatalf("commands %v", got)
	}
}
