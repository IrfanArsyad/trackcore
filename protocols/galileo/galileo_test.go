package galileo

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/checksum"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/galileo"

// TestFixtures runs every upstream-extracted and hand-written fixture
// (PR-014: framing, identity, tags, Iridium, photo, ACKs, commands,
// malformed and fragmented input).
func TestFixtures(t *testing.T) { protocoltest.RunFixtures(t, New(), fixtures) }

// TestFramingInvariants checks coalesced, byte-by-byte and random chunked
// reassembly of every frame-checked fixture.
func TestFramingInvariants(t *testing.T) { protocoltest.FramingInvariants(t, New(), fixtures) }

// TestUpstreamInSync fails when committed upstream fixtures drift from the
// pinned upstream test classes (requires TRACKCORE_UPSTREAM_DIR).
func TestUpstreamInSync(t *testing.T) {
	for _, c := range []string{"GalileoProtocolDecoderTest", "GalileoFrameDecoderTest", "GalileoProtocolEncoderTest"} {
		t.Run(c, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: c, Protocol: ID}, fixtures)
		})
	}
}

// FuzzGalileo fuzzes Frame/Decode with the fixture corpus as seeds.
func FuzzGalileo(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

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
	if !ok || got.Status != protocol.StatusImplemented || got.DefaultPort != 5034 {
		t.Fatalf("manifest %+v", got)
	}
	if cmds := r.SupportedCommands(ID); len(cmds) != 2 {
		t.Fatalf("commands %v", cmds)
	}
}

func identified() *protocol.Session {
	s := protocoltest.NewSession(New().Manifest(), "tcp")
	s.UniqueID = "868204001269934"
	return s
}

// packet builds a main or photo packet with a valid trailing CRC.
func packet(header byte, payload []byte) []byte {
	b := []byte{header, byte(len(payload)), byte(len(payload) >> 8)}
	b = append(b, payload...)
	crc := checksum.CRC16Modbus.Sum16(b)
	return append(b, byte(crc), byte(crc>>8))
}

func TestPhotoTransfer(t *testing.T) {
	a := New()
	s := identified()
	jpeg := bytes.Repeat([]byte{0xAB}, 300)
	part := func(n byte, data []byte) []byte { return packet(headerPhoto, append([]byte{n}, data...)) }
	for i, chunk := range [][]byte{jpeg[:200], jpeg[200:]} {
		in := part(byte(i), chunk)
		if n, err := a.Frame(in, s); err != nil || n != len(in) {
			t.Fatalf("frame %d %v", n, err)
		}
		res, err := a.Decode(in, s)
		if err != nil || len(res.Positions) != 0 || len(res.Responses) != 1 || res.Responses[0][0] != 0x07 ||
			!bytes.Equal(res.Responses[0][1:], in[len(in)-2:]) {
			t.Fatalf("chunk %d: %+v %v", i, res, err)
		}
	}
	res, err := a.Decode(part(2, nil), s)
	if err != nil || len(res.Media) != 1 || !bytes.Equal(res.Media[0].Data, jpeg) || len(res.Positions) != 1 {
		t.Fatalf("final: %+v %v", res, err)
	}
	if res.Positions[0].Attributes[protocol.KeyImage] != res.Media[0].Name || !res.Positions[0].Outdated {
		t.Fatalf("image attribute %v", res.Positions[0].Attributes)
	}
	// bounded: oversize photo is dropped, transfer still acknowledged
	s.Options = map[string]string{"mediaMaxBytes": "100"}
	if res, err := a.Decode(part(0, jpeg[:200]), s); err != nil || len(res.Responses) != 1 {
		t.Fatalf("bounded chunk: %+v %v", res, err)
	}
	if res, err := a.Decode(part(1, nil), s); err != nil || len(res.Media) != 0 || len(res.Positions) != 0 {
		t.Fatalf("bounded final: %+v %v", res, err)
	}
	// final part on an unidentified connection
	if _, err := a.Decode(part(1, nil), protocoltest.NewSession(a.Manifest(), "tcp")); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("unidentified final: %v", err)
	}
}

func TestCompressedPacket(t *testing.T) {
	a := New()
	s := identified()
	// minimal data set: 1 spare bit, 25 bits seconds since year start,
	// 1 bit invalid flag, 22 bits longitude, 21 bits latitude, 1 bit alarm.
	mds := packBits([][2]int{{0, 1}, {86400 + 3600, 25}, {0, 1}, {2097152 + 23302, 22}, {1048576 + 11650, 21}, {1, 1}}, 10)
	payload := append(mds, 0x02, 0x41, 0xd4)    // tags: power, odometer
	payload = append(payload, 0x10, 0x30)       // power 12.304 V
	payload = append(payload, 0x10, 0x27, 0, 0) // odometer 10000
	in := packet(headerCompressed, payload)
	res, err := a.Decode(in, s)
	if err != nil || len(res.Positions) != 1 || hex.EncodeToString(res.Responses[0]) != "02"+hex.EncodeToString(in[len(in)-2:]) {
		t.Fatalf("compressed: %+v %v", res, err)
	}
	p := res.Positions[0]
	want := protocoltest.FixedNow
	if p.FixTime.Year() != want.Year() || p.FixTime.YearDay() != 2 || p.FixTime.Hour() != 1 {
		t.Fatalf("time %s", p.FixTime)
	}
	if lon := 360*float64(2097152+23302)/4194304.0 - 180; p.Longitude != lon {
		t.Fatalf("longitude %v", p.Longitude)
	}
	if p.Attributes[protocol.KeyPower] != 12.304 || p.Attributes[protocol.KeyOdometer] != int64(10000) {
		t.Fatalf("attributes %v", p.Attributes)
	}
	if p.Attributes[protocol.KeyAlarm] != protocol.AlarmGeneral || !p.Valid {
		t.Fatalf("flags %v valid %v", p.Attributes, p.Valid)
	}
	if _, err := a.Decode(in, protocoltest.NewSession(a.Manifest(), "tcp")); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("unidentified compressed: %v", err)
	}
}

// packBits writes (value, width) fields MSB first into n bytes.
func packBits(fields [][2]int, n int) []byte {
	out := make([]byte, n)
	pos := 0
	for _, f := range fields {
		for i := f[1] - 1; i >= 0; i-- {
			if f[0]>>uint(i)&1 == 1 {
				out[pos/8] |= 0x80 >> uint(pos%8)
			}
			pos++
		}
	}
	return out
}

func TestBitReader(t *testing.T) {
	b := newBitReader([]byte{0b10110011, 0b01011100})
	if b.read(1) != 1 || b.read(3) != 0b011 || b.read(6) != 0b001101 || b.read(6) != 0b011100 {
		t.Fatal("bit order")
	}
	if b.read(4) != 0 {
		t.Fatal("exhausted reader must return zero")
	}
}

func TestEncode(t *testing.T) {
	a := New()
	s := identified()
	s.UniqueID = "123456789012345"
	out, err := a.Encode(protocol.Command{Type: protocol.CommandOutputControl,
		Attributes: map[string]any{"index": int64(1), "data": "1"}}, s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("Out 1,1")) || out[1] != byte(15+7+11) {
		t.Fatalf("output control %x", out)
	}
	crc := checksum.CRC16Modbus.Sum16(out[:len(out)-2])
	if out[len(out)-2] != byte(crc) || out[len(out)-1] != byte(crc>>8) {
		t.Fatal("crc")
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom}, s); !errors.Is(err, ErrMissingData) {
		t.Fatalf("missing data: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom,
		Attributes: map[string]any{"data": string(bytes.Repeat([]byte{'a'}, 256))}}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{"data": "x"}},
		protocoltest.NewSession(a.Manifest(), "tcp")); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("no unique id: %v", err)
	}
}
