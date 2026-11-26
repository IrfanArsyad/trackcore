package gt06

import (
	"bytes"
	"errors"
	"math"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

func newSession() *protocol.Session {
	return protocoltest.NewSession(New().Manifest(), "tcp")
}

func decodeAll(t *testing.T, a *Adapter, s *protocol.Session, data []byte) []*protocol.Result {
	t.Helper()
	frames, consumed, err := framing.Split(a, data, s, MaxFrame)
	if err != nil || consumed != len(data) {
		t.Fatalf("split: consumed %d/%d err %v", consumed, len(data), err)
	}
	var out []*protocol.Result
	for _, fr := range frames {
		res, err := a.Decode(fr, s)
		if err != nil {
			t.Fatalf("decode %x: %v", fr, err)
		}
		if res.Identify != "" {
			s.UniqueID = res.Identify
		}
		out = append(out, res)
	}
	return out
}

func TestSimRoundTrip(t *testing.T) {
	a := New()
	s := newSession()
	login, err := a.SimLogin(protocol.TCP, "359710049095095", 1)
	if err != nil {
		t.Fatal(err)
	}
	res := decodeAll(t, a, s, login.Data)
	if len(res) != 1 || res[0].Identify != "359710049095095" || len(res[0].Responses) != login.Acks {
		t.Fatalf("login: %+v", res)
	}
	if !verifyFrameCRC(login.Data) || !verifyFrameCRC(res[0].Responses[0]) {
		t.Fatal("login/ack CRC")
	}
	base := time.Date(2025, 2, 3, 4, 5, 6, 0, time.UTC)
	samples := []protocol.Sample{
		{Time: base, Latitude: -6.2884, Longitude: 106.7180, Speed: protocol.MpsFromKph(42), Course: 271, Satellites: 11,
			Valid: true, Ignition: true, MCC: 510, MNC: 1, LAC: 8211, CellID: 123456},
		{Time: base.Add(30 * time.Second), Latitude: 51.5, Longitude: -0.12, Speed: 0, Course: 0, Satellites: 4,
			Valid: false, Ignition: false, MCC: 234, MNC: 15, LAC: 1, CellID: 2},
		{Time: base.Add(60 * time.Second), Latitude: -6.29, Longitude: 106.72, Speed: protocol.MpsFromKph(10), Course: 90,
			Satellites: 8, Valid: true, Ignition: true, Alarm: protocol.AlarmSOS, Battery: 3.95, MCC: 510, MNC: 1, LAC: 8211, CellID: 7},
	}
	msg, err := a.SimPositions(protocol.TCP, "359710049095095", 10, samples)
	if err != nil {
		t.Fatal(err)
	}
	res = decodeAll(t, a, s, msg.Data)
	if len(res) != len(samples) {
		t.Fatalf("decoded %d frames", len(res))
	}
	acks := 0
	for i, r := range res {
		acks += len(r.Responses)
		if len(r.Positions) != 1 {
			t.Fatalf("sample %d: %d positions", i, len(r.Positions))
		}
		p, want := r.Positions[0], samples[i]
		if !p.FixTime.Equal(want.Time) || p.Valid != want.Valid {
			t.Errorf("sample %d: time/valid %v %v", i, p.FixTime, p.Valid)
		}
		if math.Abs(p.Latitude-want.Latitude) > 1e-6 || math.Abs(p.Longitude-want.Longitude) > 1e-6 {
			t.Errorf("sample %d: coordinates %v,%v", i, p.Latitude, p.Longitude)
		}
		if math.Abs(protocol.KphFromMps(p.Speed)-protocol.KphFromMps(want.Speed)) > 0.5 || p.Course != want.Course {
			t.Errorf("sample %d: speed/course %v %v", i, p.Speed, p.Course)
		}
		if p.Attributes[protocol.KeyIgnition] != want.Ignition || p.Attributes[protocol.KeySatellites] != want.Satellites {
			t.Errorf("sample %d: ignition/sat %v %v", i, p.Attributes[protocol.KeyIgnition], p.Attributes[protocol.KeySatellites])
		}
		c := p.Network.CellTowers[0]
		if c.MCC != want.MCC || c.MNC != want.MNC || c.LAC != want.LAC || c.CellID != want.CellID {
			t.Errorf("sample %d: cell %+v", i, c)
		}
		alarm, _ := p.Attributes[protocol.KeyAlarm].(string)
		if alarm != want.Alarm {
			t.Errorf("sample %d: alarm %q want %q", i, alarm, want.Alarm)
		}
	}
	if acks != msg.Acks {
		t.Fatalf("acks %d, builder said %d", acks, msg.Acks)
	}
	hb, err := a.SimHeartbeat(protocol.TCP, "359710049095095", 99)
	if err != nil {
		t.Fatal(err)
	}
	if res := decodeAll(t, a, s, hb.Data); len(res[0].Responses) != hb.Acks || !res[0].Positions[0].Outdated {
		t.Fatalf("heartbeat %+v", res[0])
	}
}

func TestSimAlarmMapping(t *testing.T) {
	a := New()
	for alarm := range alarmCodes {
		s := newSession()
		s.UniqueID = "1"
		b, err := BuildLocation(protocol.Sample{Time: time.Unix(1700000000, 0), Valid: true, Alarm: alarm}, 1)
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Decode(b, s)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Positions[0].Attributes[protocol.KeyAlarm]; got != alarm {
			t.Errorf("alarm %s decoded as %v", alarm, got)
		}
	}
	if _, err := BuildLocation(protocol.Sample{Alarm: "nonexistent"}, 1); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unknown alarm: %v", err)
	}
	if _, err := BuildLogin("12ab", 1); err == nil {
		t.Fatal("non-numeric IMEI accepted")
	}
	if _, err := a.SimLogin(protocol.UDP, "1", 1); err == nil {
		t.Fatal("udp accepted")
	}
	if _, err := a.SimPositions(protocol.TCP, "1", 1, nil); err == nil {
		t.Fatal("empty samples accepted")
	}
}

func TestSimSplitResponse(t *testing.T) {
	a := New()
	var stream []byte
	var want [][]byte
	for i, typ := range []int{msgLogin, msgGPSLBS2, msgStatus, msgTimeRequest} {
		r := response(false, typ, uint16(i), nil)
		want = append(want, r)
		stream = append(stream, r...)
	}
	ext := response(true, msgAZ735GPS, 7, []byte{1, 2, 3})
	want = append(want, ext)
	stream = append(stream, ext...)
	var got [][]byte
	var buf []byte
	for _, b := range stream { // byte by byte
		buf = append(buf, b)
		for {
			n, err := a.SimSplitResponse(protocol.TCP, buf)
			if errors.Is(err, protocol.ErrNeedMore) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, append([]byte(nil), buf[:n]...))
			buf = buf[n:]
		}
	}
	if len(got) != len(want) || len(buf) != 0 {
		t.Fatalf("split %d responses, remainder %d", len(got), len(buf))
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("response %d: %x != %x", i, got[i], want[i])
		}
	}
}

func TestFrameBounds(t *testing.T) {
	a := New()
	s := newSession()
	// oversize: a declared 0x7979 length with no CRLF is bounded by MaxFrame
	huge := make([]byte, MaxFrame)
	copy(huge, []byte{0x79, 0x79, 0xff, 0xff, 0x22})
	if _, _, err := framing.Next(a, huge, s, MaxFrame); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("expected ErrFrameTooLarge, got %v", err)
	}
	if _, _, err := framing.Next(a, huge[:MaxFrame-1], s, MaxFrame); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("expected ErrNeedMore below the bound, got %v", err)
	}
	// noise is skipped without allocation
	if _, skip, err := framing.Next(a, []byte{1, 2, 3, 0x78}, s, MaxFrame); err != nil || skip != 3 {
		t.Fatalf("skip %d err %v", skip, err)
	}
	// upstream over-declared login (Gt06FrameDecoderTest) frames at CRLF
	login := binary.MustHex("78780d0103563140414198583c0d0a")
	if n, err := a.Frame(login, s); err != nil || n != len(login) {
		t.Fatalf("over-declared login: %d %v", n, err)
	}
	// fragmented frame with embedded CRLF in its payload is not cut early
	serial := binary.MustHex("797900109b0344373532304136320d0a000f87f00d0a")
	if _, err := a.Frame(serial[:16], s); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatalf("embedded CRLF prefix: %v", err)
	}
	if n, err := a.Frame(serial, s); err != nil || n != len(serial) {
		t.Fatalf("embedded CRLF frame: %d %v", n, err)
	}
}

func TestPhotoReassembly(t *testing.T) {
	a := New()
	s := newSession()
	s.UniqueID = "123456789012345"
	photo := bytes.Repeat([]byte{0xab}, 1500)
	info := binary.NewWriter(64)
	info.Zero(6 + 1 + 4 + 4 + 1 + 1 + 1)
	info.I32(int32(len(photo)))
	info.I32(42)
	res, err := a.Decode(response(false, msgX1PhotoInfo, 1, info.Bytes()), s)
	if err != nil || len(res.Responses) != 1 {
		t.Fatalf("photo info: %v %+v", err, res)
	}
	for off := 0; off < len(photo); off += 1024 {
		end := off + 1024
		if end > len(photo) {
			end = len(photo)
		}
		w := binary.NewWriter(2048)
		w.I32(42)
		w.U32(uint32(off))
		w.U16(uint16(end - off))
		w.Write(photo[off:end])
		res, err = a.Decode(response(true, msgX1PhotoData, 3, w.Bytes()), s) // 0x36 reaches the photo branch only with a 0x7979 header (upstream branch order)
		if err != nil {
			t.Fatalf("photo data: %v", err)
		}
	}
	if len(res.Media) != 1 || !bytes.Equal(res.Media[0].Data, photo) || res.Media[0].ContentType != "image/jpeg" {
		t.Fatalf("media %+v", res.Media)
	}
	// oversize photo announcements are rejected
	s.Options = map[string]string{"mediaBufferSize": "1000"}
	if _, err := a.Decode(response(false, msgX1PhotoInfo, 1, info.Bytes()), s); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("oversize photo: %v", err)
	}
	// data without info is invalid
	if _, err := a.Decode(response(true, msgX1PhotoData, 2, make([]byte, 10)), s); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("orphan photo data: %v", err)
	}
}

func TestLoginTimezoneExtension(t *testing.T) {
	a := New()
	s := newSession()
	// login with extension bits: +08:00 -> 800 << 4
	content := binary.MustHex("0359710049095095")
	w := binary.NewWriter(32)
	w.Write(content)
	w.U16(0x0001)       // type identifier
	w.U16(800<<4 | 0x0) // east, +8:00
	res, err := a.Decode(response(false, msgLogin, 1, w.Bytes()), s)
	if err != nil || res.Identify != "359710049095095" {
		t.Fatalf("login: %v %+v", err, res)
	}
	s.UniqueID = res.Identify
	b, _ := BuildLocation(protocol.Sample{Time: time.Date(2024, 1, 1, 8, 0, 0, 0, time.UTC), Valid: true}, 2)
	res, err = a.Decode(b, s)
	if err != nil {
		t.Fatal(err)
	}
	// device local 08:00 at +08:00 is 00:00 UTC
	if got := res.Positions[0].FixTime; !got.Equal(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("timezone not applied: %v", got)
	}
	// option overrides the login extension
	s2 := newSession()
	s2.Options = map[string]string{"timezone": "Asia/Jakarta"}
	if _, err := a.Decode(response(false, msgLogin, 1, w.Bytes()), s2); err != nil {
		t.Fatal(err)
	}
	s2.UniqueID = "1"
	res, _ = a.Decode(b, s2)
	if got := res.Positions[0].FixTime; !got.Equal(time.Date(2024, 1, 1, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("option zone not applied: %v", got)
	}
}
