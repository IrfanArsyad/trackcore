package gt06

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/gt06"

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-001: frame parser, login/identity, position/sensor decoding, alarms,
// ACKs, commands, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 4 {
		t.Fatalf("expected upstream and hand-written fixtures, got %d files", len(files))
	}
	for _, f := range files {
		base := filepath.Base(f.Path())
		for i := range f.Steps {
			if reason, ok := noFrameCheck[fmt.Sprintf("%s:%d", base, f.Steps[i].Line)]; ok && reason != "" {
				off := false
				f.Steps[i].FrameCheck = &off // decode is still verified
			}
		}
		t.Run(strings.TrimSuffix(base, ".json"), func(t *testing.T) { protocoltest.RunFile(t, New(), f) })
	}
}

// noFrameCheck lists upstream decoder vectors that are not single frames, so
// only the Frame()==len(input) parity assertion is disabled (reviewed).
var noFrameCheck = map[string]string{
	"upstream-Gt06ProtocolDecoderTest-testDecode.json:294": "vector truncated upstream: ends in 0x0d without 0x0a",
	"upstream-Gt06ProtocolDecoderTest-testDecode.json:613": "vector is three concatenated 0x7979 frames passed to the decoder at once",
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"Gt06ProtocolDecoderTest", "Gt06FrameDecoderTest", "Gt06ProtocolEncoderTest"} {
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

// FuzzGt06 fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzGt06(f *testing.F) {
	protocoltest.FuzzAdapterWith(f, New(), fixtures, protocoltest.FuzzOptions{SkipIncrementalEquivalence: true}) // upstream CRLF fallback framing depends on arrival
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != "implemented" || m.DefaultPort != 5023 {
		t.Fatalf("manifest %+v", m)
	}
	cmds := r.SupportedCommands(ID)
	if len(cmds) != 3 {
		t.Fatalf("commands %v", cmds)
	}
}
