package naviset

import (
	"testing"

	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/naviset"

// TestFixtures runs every upstream-extracted, derived and synthetic fixture.
func TestFixtures(t *testing.T) { protocoltest.RunFixtures(t, New(), fixtures) }

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"NavisetProtocolDecoderTest", "NavisetFrameDecoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked decoder vector.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), fixtures)
}

// FuzzNaviset fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzNaviset(f *testing.F) {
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
	if !ok || got.Status != "implemented" || got.DefaultPort != 5194 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != "custom" {
		t.Fatalf("commands %v", cmds)
	}
}
