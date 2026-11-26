package jt600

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

const fixtures = "../../tests/fixtures/protocols/jt600"

var upstreamClasses = []string{"Jt600ProtocolDecoderTest", "Jt600FrameDecoderTest", "Jt600ProtocolEncoderTest"}

const frameTest = "upstream-Jt600FrameDecoderTest-testDecode.json"

func newKit() groupctest.Kit {
	return groupctest.Kit{
		Dir: fixtures,
		// WLNET peripheral vectors are frame decoder output: already
		// unescaped, they contain raw ')' bytes inside the frame.
		Unframed: func(in []byte) bool { return len(in) > 0 && in[0] == '(' && bytes.Contains(in, []byte("WLNET,5,")) },
		// Jt600FrameDecoder emits unescaped "(" frames; here Frame only
		// delimits and Decode unescapes. TestFrameDecoderUnescaped verifies
		// the frame decoder vectors through Frame+Unescape instead.
		Skip: map[string]string{frameTest + ":13": "frame unescaping happens in Decode; verified by TestFrameDecoderUnescaped"},
	}
}

func TestFixtures(t *testing.T) { newKit().Run(t, New()) }

// TestFrameDecoderUnescaped checks every upstream frame decoder vector:
// Frame splits the input and Unescape yields exactly the upstream frames.
func TestFrameDecoderUnescaped(t *testing.T) {
	files := newKit().Load(t)
	checked := 0
	for _, f := range files {
		if filepath.Base(f.Path()) != frameTest {
			continue
		}
		s := protocoltest.NewSession(New().Manifest(), "tcp")
		for _, st := range f.Steps {
			in, err := hex.DecodeString(st.Input)
			if err != nil {
				t.Fatal(err)
			}
			frames, consumed, err := framing.Split(New(), in, s, MaxFrame)
			if err != nil || consumed != len(in) {
				t.Fatalf("line %d: consumed %d/%d err %v", st.Line, consumed, len(in), err)
			}
			if len(frames) != len(*st.Expect.Frames) {
				t.Fatalf("line %d: %d frames, expected %d", st.Line, len(frames), len(*st.Expect.Frames))
			}
			for i, fr := range frames {
				if got := hex.EncodeToString(Unescape(fr)); got != (*st.Expect.Frames)[i] {
					t.Fatalf("line %d frame %d: %s, expected %s", st.Line, i, got, (*st.Expect.Frames)[i])
				}
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("frame decoder fixture missing")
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

func FuzzJt600(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5014 {
		t.Fatalf("manifest %+v", m)
	}
	if got := r.SupportedCommands(ID); len(got) != len(commands) {
		t.Fatalf("commands %v", got)
	}
}
