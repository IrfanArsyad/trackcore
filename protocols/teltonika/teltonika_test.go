package teltonika

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/checksum"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

const fixtures = "../../tests/fixtures/protocols/teltonika"

func TestManifestValid(t *testing.T) {
	m := New().Manifest()
	if err := registry.Validate(m, true, false); err != nil {
		t.Fatal(err)
	}
	r := registry.New()
	if err := r.Register(New()); err != nil {
		t.Fatal(err)
	}
	got := r.SupportedCommands(ID)
	if len(got) != 3 {
		t.Fatalf("commands %v", got)
	}
}

// frameCheckExempt lists upstream decoder-test vectors whose declared AVL
// data length disagrees with the vector size (the upstream decoder test feeds
// them to the decoder directly, bypassing TeltonikaFrameDecoder, which would
// not produce these frames either). Decode parity is still asserted; only the
// frame/decoder consistency check is disabled for them.
var frameCheckExempt = map[string]map[int]string{
	"upstream-TeltonikaProtocolDecoderTest-testDecode.json": {
		133: "declared data length 0, 44 bytes present",
		153: "declared 167 bytes, 165 present",
		165: "declared 199 bytes, 198 present",
		182: "declared 166 bytes, truncated vector of 33",
	},
}

// fixtureDir copies the fixtures, disabling the frame check for the
// reviewed vectors above.
func fixtureDir(t *testing.T) string {
	t.Helper()
	files, err := protocoltest.Load(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	off := false
	for _, f := range files {
		name := filepath.Base(f.Path())
		for i := range f.Steps {
			if _, ok := frameCheckExempt[name][f.Steps[i].Line]; ok {
				f.Steps[i].FrameCheck = &off
			}
		}
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFixtures(t *testing.T) { protocoltest.RunFixtures(t, New(), fixtureDir(t)) }

func TestFramingInvariants(t *testing.T) { protocoltest.FramingInvariants(t, New(), fixtureDir(t)) }

func TestUpstreamInSync(t *testing.T) {
	for _, c := range []string{"TeltonikaProtocolDecoderTest", "TeltonikaFrameDecoderTest", "TeltonikaProtocolEncoderTest"} {
		t.Run(c, func(t *testing.T) {
			upstream.CheckInSync(t, upstream.Options{TestClass: c, Protocol: ID}, fixtures)
		})
	}
}

func FuzzTeltonika(f *testing.F) { protocoltest.FuzzAdapter(f, New(), fixtures) }

func TestFrameBounds(t *testing.T) {
	s := protocol.NewSession(ID, protocol.TCP, nil)
	// declared AVL length beyond MaxFrame rejected from the 12-byte header alone
	hdr := []byte{0, 0, 0, 0, 0x7f, 0, 0, 0, 8, 1, 0, 0}
	if _, err := frame(hdr, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	neg := []byte{0, 0, 0, 0, 0xff, 0, 0, 0, 8, 1, 0, 0}
	if _, err := frame(neg, s); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("negative: %v", err)
	}
	login := []byte{0x7f, 0xff, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if _, err := frame(login, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize login: %v", err)
	}
	if _, err := frame([]byte{0, 0x0f, '1'}, s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("short: %v", err)
	}
	u := protocol.NewSession(ID, protocol.UDP, nil)
	if n, _ := frame([]byte{1, 2, 3}, u); n != 3 {
		t.Fatalf("udp datagram: %d", n)
	}
}

func TestDataBeforeLogin(t *testing.T) {
	s := protocol.NewSession(ID, protocol.TCP, nil)
	msg, err := New().SimPositions(protocol.TCP, "356307042441013", 1, []protocol.Sample{{Time: time.Unix(1700000000, 0), Valid: true, Satellites: 5}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New().Decode(msg.Data, s); !errors.Is(err, protocol.ErrNotIdentified) {
		t.Fatalf("expected ErrNotIdentified, got %v", err)
	}
}

func TestCRCMismatch(t *testing.T) {
	s := protocol.NewSession(ID, protocol.TCP, nil)
	s.UniqueID = "356307042441013"
	msg, _ := New().SimPositions(protocol.TCP, s.UniqueID, 1, []protocol.Sample{{Time: time.Unix(1700000000, 0), Valid: true, Satellites: 5}})
	bad := append([]byte(nil), msg.Data...)
	bad[len(bad)-1] ^= 0x55
	if _, err := New().Decode(bad, s); err != nil {
		t.Fatalf("default (upstream) accepts bad CRC: %v", err)
	}
	s.Options = map[string]string{"verifyCrc": "true"}
	if _, err := New().Decode(bad, s); !errors.Is(err, protocol.ErrChecksum) {
		t.Fatalf("expected checksum error, got %v", err)
	}
	if _, err := New().Decode(msg.Data, s); err != nil {
		t.Fatalf("valid CRC rejected: %v", err)
	}
}

func sample(i int) protocol.Sample {
	return protocol.Sample{
		Time: time.Date(2026, 3, 1, 10, 0, i, 0, time.UTC), Latitude: -6.2884 + float64(i)*0.001, Longitude: 106.7180,
		Altitude: 42, Speed: 12.5, Course: 271, Satellites: 9, Valid: true, Ignition: true, Power: 12.6, Battery: 4.05,
		Odometer: 123456, Alarm: protocol.AlarmBraking,
	}
}

func checkSample(t *testing.T, p protocol.Position, s protocol.Sample) {
	t.Helper()
	if !p.FixTime.Equal(s.Time) || math.Abs(p.Latitude-s.Latitude) > 1e-6 || math.Abs(p.Longitude-s.Longitude) > 1e-6 {
		t.Fatalf("location mismatch: %+v vs %+v", p, s)
	}
	if math.Abs(p.Speed-s.Speed) > 0.2 || p.Course != 271 || p.Altitude != 42 || !p.Valid {
		t.Fatalf("motion mismatch: speed %v course %v alt %v", p.Speed, p.Course, p.Altitude)
	}
	want := map[string]any{protocol.KeyIgnition: true, protocol.KeyMotion: true, protocol.KeyPower: 12.6,
		protocol.KeyBattery: 4.05, protocol.KeyOdometer: int64(123456), protocol.KeyAlarm: protocol.AlarmBraking, protocol.KeySatellites: 9}
	for k, v := range want {
		if p.Attributes[k] != v {
			t.Fatalf("%s: got %#v want %#v", k, p.Attributes[k], v)
		}
	}
}

func TestSimRoundTripTCP(t *testing.T) {
	a := New()
	s := protocol.NewSession(ID, protocol.TCP, nil)
	login, err := a.SimLogin(protocol.TCP, "356307042441013", 0)
	if err != nil || login.Acks != 1 {
		t.Fatal(err)
	}
	res, err := a.Decode(login.Data, s)
	if err != nil || res.Identify != "356307042441013" || !bytes.Equal(res.Responses[0], []byte{1}) {
		t.Fatalf("login: %+v %v", res, err)
	}
	s.UniqueID = res.Identify
	msg, err := a.SimPositions(protocol.TCP, s.UniqueID, 1, []protocol.Sample{sample(0), sample(1), sample(2)})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := a.Frame(msg.Data, s); err != nil || n != len(msg.Data) {
		t.Fatalf("frame %d %v", n, err)
	}
	res, err = a.Decode(msg.Data, s)
	if err != nil || len(res.Positions) != 3 {
		t.Fatalf("decode: %v %d", err, len(res.Positions))
	}
	for i, p := range res.Positions {
		checkSample(t, p, sample(i))
	}
	if !bytes.Equal(res.Responses[0], []byte{0, 0, 0, 3}) || res.AckPolicy != protocol.AckAfterCommit {
		t.Fatalf("ack %x %v", res.Responses, res.AckPolicy)
	}
	// response splitting: login ack, avl ack, command frame
	cmd, _ := a.Encode(protocol.Command{Type: protocol.CommandEngineStop}, s)
	stream := append(append([]byte{1, 0, 0, 0, 3}, cmd...), 0)
	var parts []int
	for len(stream) > 0 {
		n, err := a.SimSplitResponse(protocol.TCP, stream)
		if errors.Is(err, protocol.ErrNeedMore) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, n)
		stream = stream[n:]
	}
	if len(parts) != 3 || parts[0] != 1 || parts[1] != 4 || parts[2] != len(cmd) || len(stream) != 1 {
		t.Fatalf("split %v rest %d", parts, len(stream))
	}
	hb, _ := a.SimHeartbeat(protocol.TCP, "", 0)
	if res, err := a.Decode(hb.Data, s); err != nil || len(res.Positions) != 0 || len(res.Responses) != 0 {
		t.Fatalf("heartbeat %v %v", res, err)
	}
}

func TestSimRoundTripUDP(t *testing.T) {
	a := New()
	s := protocol.NewSession(ID, protocol.UDP, nil)
	if m, _ := a.SimLogin(protocol.UDP, "x", 0); m.Data != nil {
		t.Fatal("udp has no login")
	}
	msg, err := a.SimPositions(protocol.UDP, "356307042441013", 7, []protocol.Sample{sample(0)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Decode(msg.Data, s)
	if err != nil || res.Identify != "356307042441013" || len(res.Positions) != 1 {
		t.Fatalf("decode %+v %v", res, err)
	}
	checkSample(t, res.Positions[0], sample(0))
	want := []byte{0, 5, 0, 0, 1, 7, 1}
	if !bytes.Equal(res.Responses[0], want) {
		t.Fatalf("udp ack %x", res.Responses[0])
	}
	if n, _ := a.SimSplitResponse(protocol.UDP, want); n != len(want) {
		t.Fatal("udp split")
	}
}

func TestSimRejectsBadInput(t *testing.T) {
	a := New()
	if _, err := a.SimPositions(protocol.TCP, "1", 0, nil); err == nil {
		t.Fatal("expected error for no samples")
	}
	if _, err := a.SimLogin(protocol.TCP, "", 0); err == nil {
		t.Fatal("expected error for empty imei")
	}
}

func TestEncode(t *testing.T) {
	a := New()
	s := protocol.NewSession(ID, protocol.TCP, nil)
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandRebootDevice}, s); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom}, s); !errors.Is(err, ErrMissingData) {
		t.Fatalf("missing data: %v", err)
	}
	b, err := a.Encode(protocol.Command{Type: protocol.CommandEngineResume}, s)
	if err != nil || !bytes.Contains(b, []byte("setdigout 0")) {
		t.Fatalf("resume %x %v", b, err)
	}
	if _, err := a.Encode(protocol.Command{Type: protocol.CommandCustom,
		Attributes: map[string]any{"data": string(make([]byte, MaxFrame))}}, s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize command: %v", err)
	}
}

// photo transfer: announce, chunk requests, completion -> media.
func TestPhotoTransfer(t *testing.T) {
	a := New()
	s := protocol.NewSession(ID, protocol.TCP, nil)
	s.UniqueID = "123456789012345"
	jpeg := bytes.Repeat([]byte{0xAB}, 3000)
	announce := codec12Camera(t, []byte{0x01, 0, 0, 0, 9, 0, 0, byte(len(jpeg) >> 8), byte(len(jpeg))})
	res, err := a.Decode(announce, s)
	if err != nil || len(res.Responses) != 1 || res.AckPolicy != protocol.AckImmediate {
		t.Fatalf("announce: %+v %v", res, err)
	}
	if got := hex.EncodeToString(res.Responses[0]); got != hex.EncodeToString(imageRequest(9, 0, 2048)) {
		t.Fatalf("request %s", got)
	}
	chunk := func(off int, data []byte) []byte {
		p := []byte{0x02, 0, 0, 0, 9, byte(off >> 24), byte(off >> 16), byte(off >> 8), byte(off), byte(len(data) >> 8), byte(len(data))}
		return codec12Camera(t, append(p, data...))
	}
	res, err = a.Decode(chunk(0, jpeg[:2048]), s)
	if err != nil || len(res.Responses) != 1 || len(res.Positions) != 0 {
		t.Fatalf("chunk1: %+v %v", res, err)
	}
	res, err = a.Decode(chunk(2048, jpeg[2048:]), s)
	if err != nil || len(res.Media) != 1 || !bytes.Equal(res.Media[0].Data, jpeg) || len(res.Positions) != 1 {
		t.Fatalf("chunk2: %+v %v", res, err)
	}
	if res.Positions[0].Attributes[protocol.KeyImage] != res.Media[0].Name || !res.Positions[0].Outdated {
		t.Fatalf("image attribute %v", res.Positions[0].Attributes)
	}
	// oversize announcement refused without allocation
	s.Options = map[string]string{"mediaMaxBytes": "100"}
	res, err = a.Decode(announce, s)
	if err != nil || len(res.Responses) != 0 {
		t.Fatalf("bounded: %+v %v", res, err)
	}
}

func codec12Camera(t *testing.T, payload []byte) []byte {
	t.Helper()
	n := len(payload)
	body := []byte{Codec12, 1, 0x0D, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	body = append(body, payload...)
	body = append(body, 1)
	m := len(body)
	out := []byte{0, 0, 0, 0, byte(m >> 24), byte(m >> 16), byte(m >> 8), byte(m)}
	out = append(out, body...)
	crc := checksum.CRC16IBM.Sum(body)
	return append(out, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
}
