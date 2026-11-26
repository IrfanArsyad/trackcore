package bce

// Ported from Traccar v6.17.0 (Apache-2.0) BceProtocolDecoderTest,
// BceFrameDecoderTest and BceProtocolEncoderTest@45ae7321 (fixtures under
// tests/fixtures/protocols/bce).

import (
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/bce"

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-018: framing incl. handshake, identity, mask decoding, stack ACKs,
// output control command, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	protocoltest.RunFixtures(t, New(), fixtures)
}

// TestUpstreamInSync fails when the committed upstream fixtures drift from
// the pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, class := range []string{"BceProtocolDecoderTest", "BceFrameDecoderTest", "BceProtocolEncoderTest"} {
		t.Run(class, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: ID}, fixtures)
		})
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every upstream frame.
func TestFramingInvariants(t *testing.T) {
	protocoltest.FramingInvariants(t, New(), fixtures)
}

// FuzzBce fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzBce(f *testing.F) {
	protocoltest.FuzzAdapter(f, New(), fixtures)
}

func TestManifestRegisters(t *testing.T) {
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	m, ok := r.Manifest(ID)
	if !ok || m.Status != protocol.StatusImplemented || m.DefaultPort != 5080 || !m.HasTransport(protocol.TCP) {
		t.Fatalf("manifest %+v", m)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 1 || cmds[0] != protocol.CommandOutputControl {
		t.Fatalf("commands %v", cmds)
	}
}

// TestEncodeErrors covers command validation paths.
func TestEncodeErrors(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	cmd := protocol.Command{Type: protocol.CommandOutputControl,
		Attributes: map[string]any{protocol.CommandKeyIndex: 2, protocol.CommandKeyData: "0"}}
	if _, err := a.Encode(cmd, s); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("unidentified: %v", err)
	}
	s.UniqueID = "abc"
	if _, err := a.Encode(cmd, s); err == nil {
		t.Fatal("non-numeric unique id accepted")
	}
	s.UniqueID = "123456789012345"
	out, err := a.Encode(cmd, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := protocoltest.Hex(out); got != "79df0d86487000000600410bff000000"+protocoltest.Hex([]byte{sum8(out[:len(out)-1])}) {
		t.Fatalf("output %s", got)
	}
	for _, bad := range []map[string]any{
		{protocol.CommandKeyIndex: 1},
		{protocol.CommandKeyIndex: 1, protocol.CommandKeyData: "x"},
		{protocol.CommandKeyIndex: "x", protocol.CommandKeyData: "1"},
	} {
		if _, err := a.Encode(protocol.Command{Type: protocol.CommandOutputControl, Attributes: bad}, s); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("engineStop: %v", err)
	}
}
