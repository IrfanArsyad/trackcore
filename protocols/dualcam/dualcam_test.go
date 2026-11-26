package dualcam

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/dualcam"

// TestFixtures runs every upstream-extracted and hand-written fixture
// (login/ACK, path and file requests, packet and byte transfers, media
// completion, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	protocoltest.RunFixturesWith(t, New(), fixtures, protocoltest.RunOptions{NoFrameCheck: noFrameCheck})
}

// noFrameCheck lists upstream decoder vectors that are not exactly one
// frame; decoding is still verified, only Frame(input)==len(input) is off.
var noFrameCheck = map[string]string{
	"upstream-DualcamProtocolDecoderTest-testDecode.json:25": "DATA vector declares 1026 payload bytes but carries 1396 (decoder reads only the declared length)",
}

// reviewedCopy writes the fixtures with noFrameCheck applied to a temp dir.
func reviewedCopy(t *testing.T) string {
	t.Helper()
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range files {
		base := filepath.Base(f.Path())
		for i := range f.Steps {
			if _, ok := noFrameCheck[base+":"+strconv.Itoa(f.Steps[i].Line)]; ok {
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

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"DualcamProtocolDecoderTest", "DualcamFrameDecoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every upstream frame.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), reviewedCopy(t))
}

// FuzzDualcam fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzDualcam(f *testing.F) {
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5232 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != "custom" {
		t.Fatalf("commands %v", cmds)
	}
}
