package topflytech

// Ported from Traccar v6.17.0 (Apache-2.0) TopflytechProtocolDecoderTest@45ae7321
// (fixtures under tests/fixtures/protocols/topflytech).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/topflytech"

// noFrameCheck lists upstream decoder vectors fed to the decoder without
// their frame delimiter (reviewed): only Frame()==len(input) is disabled.
var noFrameCheck = map[string]string{
	"upstream-TopflytechProtocolDecoderTest-testDecode.json:13": "upstream feeds the message without its ')' delimiter",
}

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-013: framing, identity, position decoding, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtures, protocoltest.RunOptions{NoFrameCheck: noFrameCheck})
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test class (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	upstream.CheckInSync(t, upstream.Options{TestClass: "TopflytechProtocolDecoderTest", Protocol: ID}, fixtures)
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), reviewedCopy(t))
}

// reviewedCopy writes the fixtures with noFrameCheck applied to a temp dir.
func reviewedCopy(t testing.TB) string {
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range files {
		base := filepath.Base(f.Path())
		for i := range f.Steps {
			if _, ok := noFrameCheck[fmt.Sprintf("%s:%d", base, f.Steps[i].Line)]; ok {
				off := false
				f.Steps[i].FrameCheck = &off
			}
		}
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, base), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// FuzzTopflytech fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzTopflytech(f *testing.F) {
	protocoltest.FuzzAdapter(f, New(), fixtures)
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != protocol.StatusImplemented || m.DefaultPort != 5047 || !m.HasTransport(protocol.TCP) {
		t.Fatalf("manifest %+v", m)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 0 {
		t.Fatalf("commands %v", cmds)
	}
	if _, err := New().Encode(protocol.Command{Type: protocol.CommandCustom}, nil); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("encode: %v", err)
	}
}
