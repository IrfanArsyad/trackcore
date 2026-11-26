package ruptela

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/checksum"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/ruptela"

// noFrameCheck lists upstream decoder vectors that are not single frames
// (the upstream test feeds them to the decoder without the length-field
// frame decoder); only the Frame()==len(input) assertion is disabled.
var noFrameCheck = map[string]string{
	"upstream-RuptelaProtocolDecoderTest-testDecode.json:35": "declared length 0x0011 (21-byte frame) but 40 bytes present",
	"upstream-RuptelaProtocolDecoderTest-testDecode.json:43": "declared length 0x000b (15-byte frame) but 52 bytes present",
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

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-010: framing, identity, records, extended records, DTCs, files,
// command replies, ACKs, commands, malformed and fragmented input).
func TestFixtures(t *testing.T) {
	dir := reviewedCopy(t)
	files, err := protocoltest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 4 {
		t.Fatalf("expected upstream and hand-written fixtures, got %d", len(files))
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f.Path()), ".json"), func(t *testing.T) { protocoltest.RunFile(t, New(), f) })
	}
}

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture.
func TestFramingInvariants(t *testing.T) { protocoltest.FramingInvariants(t, New(), reviewedCopy(t)) }

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, c := range []string{"RuptelaProtocolDecoderTest", "RuptelaProtocolEncoderTest"} {
		t.Run(c, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: c, Protocol: ID}, fixtures)
		})
	}
}

// FuzzRuptela fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzRuptela(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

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
	if !ok || got.Status != protocol.StatusImplemented || got.DefaultPort != 5046 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 10 {
		t.Fatalf("commands %v", cmds)
	}
}

const imei = "000000012345678"

// packet builds a frame: length, IMEI, type, payload, CRC-16/KERMIT.
func packet(typ byte, payload []byte) []byte {
	body := []byte{0, 0, 0, 0, 0, 0xbc, 0x61, 0x4e, typ} // 12345678
	body = append(body, payload...)
	b := []byte{byte(len(body) >> 8), byte(len(body))}
	b = append(b, body...)
	crc := checksum.CRC16Kermit.Sum16(body)
	return append(b, byte(crc>>8), byte(crc))
}

func TestFileTransfer(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	name := []byte("PHOTO001")
	part := func(cur int, data []byte) []byte {
		p := append([]byte{2, 0}, name...)
		p = append(p, 0, 2, byte(cur>>8), byte(cur))
		return packet(msgFiles, append(p, data...))
	}
	res, err := a.Decode(part(0, []byte{1, 2, 3}), s)
	if err != nil || res.Identify != imei || len(res.Positions) != 0 || len(res.Responses) != 1 {
		t.Fatalf("part 0: %+v %v", res, err)
	}
	want := encodeContent(msgFiles, append(append([]byte{2, 0}, name...), 0, 1))
	if !bytes.Equal(res.Responses[0], want) {
		t.Fatalf("next part request %x want %x", res.Responses[0], want)
	}
	res, err = a.Decode(part(1, []byte{4, 5}), s)
	if err != nil || len(res.Media) != 1 || !bytes.Equal(res.Media[0].Data, []byte{1, 2, 3, 4, 5}) || len(res.Positions) != 1 {
		t.Fatalf("part 1: %+v %v", res, err)
	}
	if res.Positions[0].Attributes[protocol.KeyImage] != res.Media[0].Name || !res.Positions[0].Outdated {
		t.Fatalf("image %v", res.Positions[0].Attributes)
	}
	s.Options = map[string]string{"mediaMaxBytes": "2"}
	if _, err := a.Decode(part(0, []byte{1, 2, 3}), s); err != nil {
		t.Fatal(err)
	}
	if res, err := a.Decode(part(1, []byte{4}), s); err != nil || len(res.Media) != 0 || len(res.Positions) != 0 {
		t.Fatalf("bounded: %+v %v", res, err)
	}
}

func TestIdentificationAndCommandReplies(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	res, err := a.Decode(packet(msgIdentification, []byte{1, 2, 3}), s)
	if err != nil || res.Identify != imei || hex.EncodeToString(res.Responses[0]) != hex.EncodeToString(encodeContent(msgIdentification, []byte{1})) {
		t.Fatalf("identification %+v %v", res, err)
	}
	res, err = a.Decode(packet(msgSetIO, []byte{1}), s)
	if err != nil || len(res.Positions) != 1 || res.Positions[0].Attributes[protocol.KeyResult] != "1" ||
		len(res.CommandResults) != 1 || res.CommandResults[0].Result != "1" {
		t.Fatalf("set io %+v %v", res, err)
	}
	res, err = a.Decode(packet(msgDeviceVersion, []byte(" FW 1.2 \r\n")), s)
	if err != nil || res.Positions[0].Attributes[protocol.KeyResult] != "FW 1.2" || res.Positions[0].Attributes[protocol.KeyType] != msgDeviceVersion {
		t.Fatalf("version %+v %v", res, err)
	}
	res, err = a.Decode(packet(msgSetOdometer, nil), s)
	if err != nil || len(res.Positions) != 0 {
		t.Fatalf("unhandled reply %+v %v", res, err)
	}
}

func TestCRCOption(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	good := packet(msgHeartbeat, nil)
	bad := append([]byte(nil), good...)
	bad[len(bad)-1] ^= 0x5a
	if _, err := a.Decode(bad, s); err != nil {
		t.Fatalf("default (upstream) accepts bad CRC: %v", err)
	}
	s.Options = map[string]string{"verifyCrc": "true"}
	if _, err := a.Decode(bad, s); !errors.Is(err, protocol.ErrChecksum) {
		t.Fatalf("expected checksum error, got %v", err)
	}
	if _, err := a.Decode(good, s); err != nil {
		t.Fatalf("valid CRC rejected: %v", err)
	}
}

func TestEncodeErrors(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "tcp")
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandRebootDevice}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	for _, typ := range []string{protocol.CommandCustom, protocol.CommandConfiguration, protocol.CommandSetConnection} {
		if _, err := a.Encode(protocol.Command{Type: typ}, s); !errors.Is(err, ErrMissingData) {
			t.Fatalf("%s missing data: %v", typ, err)
		}
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandOutputControl,
		Attributes: map[string]any{"index": "x"}}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("bad integer: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom,
		Attributes: map[string]any{"data": strings.Repeat("z", 70000)}}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
}
