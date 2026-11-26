package progress

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/progress"

// TestFixtures runs the upstream-extracted and hand-written fixtures.
func TestFixtures(t *testing.T) { protocoltest.RunFixtures(t, New(), fixtures) }

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test class (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	upstream.CheckInSync(t, upstream.Options{TestClass: "ProgressProtocolDecoderTest", Protocol: ID}, fixtures)
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture input.
func TestFramingInvariants(t *testing.T) { protocoltest.FramingInvariants(t, New(), fixtures) }

// FuzzProgress fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzProgress(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

func TestManifestRegisters(t *testing.T) {
	if err := registry.Validate(New().Manifest(), true, false); err != nil {
		t.Fatal(err)
	}
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != protocol.StatusImplemented || m.DefaultPort != 5012 || !m.HasTransport(protocol.TCP) {
		t.Fatalf("manifest %+v", m)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != protocol.CommandCustom {
		t.Fatalf("commands %v", cmds)
	}
}
