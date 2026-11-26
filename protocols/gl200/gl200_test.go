package gl200

// Tests for the port of Traccar v6.17.0 (Apache-2.0) Gl200* classes @45ae7321.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/gl200"

const textTest = "upstream-Gl200TextProtocolDecoderTest-testDecode.json"

// modelResets lists upstream `decoder.setModelOverride(null)` statements
// (line numbers) the extractor cannot translate; the next step resets the
// session model to "" (no override) exactly like upstream.
var modelResets = map[string][]int{textTest: {284, 316, 666, 778}}

// noFrameCheck lists upstream decoder vectors that are not complete TCP
// frames on their own (no '$' terminator: the upstream decoder test feeds
// them to the decoder without Gl200FrameDecoder); decoding is still verified.
var noFrameCheck = map[string]string{
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:350": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:647": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:662": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:668": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:672": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:708": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:712": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:716": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:719": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:723": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:727": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:731": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:735": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:740": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:744": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:748": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:752": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:821": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:824": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:828": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:832": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:836": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:840": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
	"upstream-Gl200TextProtocolDecoderTest-testDecode.json:844": "no '$' terminator: upstream feeds the vector to the text decoder without the frame decoder",
}

// delimiterFrames are frame-decoder steps whose upstream frame excludes the
// '$' delimiter; the TrackCore frame carries it and Decode strips it
// (reviewed representation difference, decoding is identical).
var delimiterFrames = map[string]bool{"upstream-Gl200FrameDecoderTest-testDecode.json:22": true}

func loadReviewed(t testing.TB) []*protocoltest.File {
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		base := filepath.Base(f.Path())
		for _, line := range modelResets[base] {
			for i := range f.Steps {
				if f.Steps[i].Line > line {
					empty := ""
					if f.Steps[i].Session == nil {
						f.Steps[i].Session = &protocoltest.Preset{}
					}
					f.Steps[i].Session.Model = &empty
					break
				}
			}
		}
		for i := range f.Steps {
			st := &f.Steps[i]
			key := fmt.Sprintf("%s:%d", base, st.Line)
			if _, ok := noFrameCheck[key]; ok {
				off := false
				st.FrameCheck = &off
			}
			if delimiterFrames[key] && st.Expect.Frames != nil {
				var fr []string
				for _, x := range *st.Expect.Frames {
					fr = append(fr, x+"24")
				}
				st.Expect.Frames = &fr
			}
		}
	}
	return files
}

// TestFixtures runs every upstream-extracted and hand-written fixture.
func TestFixtures(t *testing.T) {
	files := loadReviewed(t)
	if len(files) < 7 {
		t.Fatalf("expected upstream and hand-written fixtures, got %d files", len(files))
	}
	for _, f := range files {
		f := f
		t.Run(strings.TrimSuffix(filepath.Base(f.Path()), ".json"), func(t *testing.T) { protocoltest.RunFile(t, New(), f) })
	}
}

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"Gl200TextProtocolDecoderTest", "Gl200BinaryProtocolDecoderTest", "Gl200FrameDecoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture vector.
func TestFramingInvariants(t *testing.T) {
	dir := t.TempDir()
	for _, f := range loadReviewed(t) {
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f.Path())), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	protocoltest.FramingInvariants(t, New(), dir)
}

// FuzzGl200 fuzzes Frame/Decode with the fixture corpus as seeds. Upstream
// text framing falls back to a NUL delimiter only when no '$' is buffered,
// which depends on arrival, so incremental equivalence is not asserted.
func FuzzGl200(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true})
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != protocol.StatusImplemented || m.DefaultPort != 5004 ||
		!m.HasTransport(protocol.TCP) || !m.HasTransport(protocol.UDP) {
		t.Fatalf("manifest %+v", m)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 5 {
		t.Fatalf("commands %v", cmds)
	}
}
