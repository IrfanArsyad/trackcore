package protocoltest

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
	"trackcore/internal/protocol/framing"
)

// toy is a minimal length-prefixed protocol used to exercise the runner:
//
//	0xAA len(1) type(1) payload crc8(1)
//	type 1 = login (payload = ASCII id), response 0xAA 01 81 crc
//	type 2 = position (lat i32, lon i32, speed u8 km/h, time u32)
type toy struct{}

func (toy) Manifest() protocol.Manifest {
	return protocol.Manifest{ID: "toy", Name: "Toy", Transports: []protocol.Transport{protocol.TCP, protocol.UDP},
		MaxFrame: 64, Status: protocol.StatusImplemented, Auth: "imei-login", Commands: []string{protocol.CommandCustom}}
}

func (toy) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if buf[0] != 0xAA {
		i := strings.IndexByte(string(buf), 0xAA)
		if i < 0 {
			return 0, protocol.Skip(len(buf))
		}
		return 0, protocol.Skip(i)
	}
	return framing.LengthField(buf, framing.LengthSpec{Offset: 1, Size: 1, Adjust: 1, Min: 4, Max: 64})
}

func (toy) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	if len(frame) < 4 {
		return nil, protocol.ErrInvalidFrame
	}
	if checksum.CRC8ROHC.Sum8(frame[:len(frame)-1]) != frame[len(frame)-1] {
		return nil, protocol.ErrChecksum
	}
	r := binary.NewReader(frame[:len(frame)-1])
	r.Skip(2)
	switch r.U8() {
	case 1:
		id := r.ASCII(r.Remaining())
		return &protocol.Result{Identify: id, Responses: [][]byte{toyFrame(0x81, nil)}}, r.Err()
	case 2:
		p := protocol.Position{Valid: true}
		p.Latitude = float64(r.I32()) / 1e6
		p.Longitude = float64(r.I32()) / 1e6
		p.Speed = protocol.MpsFromKph(float64(r.U8()))
		p.FixTime = time.Unix(int64(r.U32()), 0).UTC()
		p.DeviceTime = p.FixTime
		p.Set(protocol.KeySatellites, 7)
		p.Set(protocol.KeyIgnition, true)
		if err := r.Err(); err != nil {
			return nil, err
		}
		return &protocol.Result{Positions: []protocol.Position{p}, Responses: [][]byte{toyFrame(0x82, nil)}}, nil
	}
	return nil, protocol.ErrInvalidFrame
}

func (toy) Encode(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	if cmd.Type != protocol.CommandCustom {
		return nil, protocol.ErrUnsupportedCommand
	}
	return toyFrame(0x10, []byte(cmd.String(protocol.CommandKeyData))), nil
}

func toyFrame(typ byte, payload []byte) []byte {
	b := []byte{0xAA, byte(len(payload) + 1), typ}
	b = append(b, payload...)
	return append(b, checksum.CRC8ROHC.Sum8(b))
}

func toyPosition(lat, lon int32, kph byte, ts uint32) []byte {
	w := binary.NewWriter(64)
	w.I32(lat)
	w.I32(lon)
	w.U8(kph)
	w.U32(ts)
	return toyFrame(2, w.Bytes())
}

const toyFixture = `{
  "protocol": "toy",
  "transport": "tcp",
  "provenance": {"kind": "synthetic", "notes": "runner self-test"},
  "frameCheck": true,
  "steps": [
    {"input": "%s", "expect": {}},
    {"input": "%s", "expect": {"identify": "123456789012345", "responses": ["%s"]}},
    {"input": "%s", "expect": {"responses": ["%s"], "ackPolicy": "afterCommit", "positions": [
      {"fixTime": "2024-01-02T03:04:05Z", "valid": true, "latitude": -6.3, "longitude": 106.7, "speedKnots": 32.39742,
       "attributes": {"sat": 7, "ignition": true, "missing": null}, "attributeTypes": {"sat": "integer", "ignition": "boolean"}}]}},
    {"mode": "stream", "chunks": ["%s", "%s"], "expect": {"positions": [{"checks": "none"}, {"checks": "none"}]}},
    {"mode": "frame", "input": "ff%saa", "expect": {"frames": ["%s"], "remainder": "aa"}},
    {"input": "%s", "expect": {"error": "checksum"}},
    {"mode": "encode", "command": {"type": "custom", "attributes": {"data": "hi"}}, "expect": {"output": "%s"}},
    {"mode": "encode", "command": {"type": "engineStop"}, "expect": {"error": "unsupported"}}
  ]
}`

func writeToyFixture(t *testing.T) string {
	t.Helper()
	pos := toyPosition(-6300000, 106700000, 60, 1704164645)
	posHex := Hex(pos)
	bad := append([]byte(nil), pos...)
	bad[len(bad)-1] ^= 1
	login := toyFrame(1, []byte("123456789012345"))
	both := append(append([]byte(nil), pos...), pos...)
	body := fmt.Sprintf(toyFixture, posHex, Hex(login), Hex(toyFrame(0x81, nil)), posHex, Hex(toyFrame(0x82, nil)),
		Hex(both[:7]), Hex(both[7:]), posHex, posHex, Hex(bad), Hex(toyFrame(0x10, []byte("hi"))))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "toy.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunFixturesToy(t *testing.T) {
	RunFixtures(t, toy{}, writeToyFixture(t))
}

func TestFramingInvariantsToy(t *testing.T) {
	FramingInvariants(t, toy{}, writeToyFixture(t))
}

func TestSeedsAndMutations(t *testing.T) {
	seeds, err := Seeds(writeToyFixture(t))
	if err != nil || len(seeds) < 4 {
		t.Fatalf("seeds %d err %v", len(seeds), err)
	}
	for _, s := range seeds {
		for _, m := range Mutations(s) {
			CheckRobust(t, toy{}, toy{}.Manifest(), m)
		}
	}
}

func FuzzToy(f *testing.F) {
	dir := f.TempDir()
	pos := toyPosition(1, 2, 3, 4)
	_ = os.WriteFile(filepath.Join(dir, "seed.json"), []byte(fmt.Sprintf(
		`{"protocol":"toy","provenance":{"kind":"synthetic","notes":"seed"},"steps":[{"input":"%s"}]}`, Hex(pos))), 0o644)
	FuzzAdapter(f, toy{}, dir)
}

func TestProblemsDetectMismatch(t *testing.T) {
	m := toy{}.Manifest()
	lat := 1.0
	st := Step{Expect: Expect{Positions: []PositionExpect{{Latitude: &lat, Attributes: map[string]any{"sat": "x"}}}}}
	out := Outcome{Positions: []protocol.Position{{Latitude: 2, FixTime: time.Now(), Attributes: map[string]any{"sat": 7}}}}
	if p := Problems(m, st, out); len(p) != 2 {
		t.Fatalf("expected 2 problems, got %v", p)
	}
	if p := Problems(m, Step{}, Outcome{Positions: make([]protocol.Position, 1)}); len(p) != 1 {
		t.Fatalf("count mismatch not detected: %v", p)
	}
	if p := Problems(m, Step{}, Outcome{Err: errors.New("boom")}); len(p) != 1 {
		t.Fatalf("error not detected: %v", p)
	}
	// ALL checks: out-of-range values are reported
	bad := Outcome{Positions: []protocol.Position{{Latitude: 91, Longitude: 0, FixTime: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC), Course: 400}}}
	if p := Problems(m, Step{Expect: Expect{Positions: []PositionExpect{{}}}}, bad); len(p) != 3 {
		t.Fatalf("sanity checks: %v", p)
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"no protocol":   `{"provenance":{"kind":"synthetic","notes":"x"},"steps":[{"input":"00"}]}`,
		"no provenance": `{"protocol":"toy","steps":[{"input":"00"}]}`,
		"upstream w/o":  `{"protocol":"toy","provenance":{"kind":"upstream-test"},"steps":[{"input":"00"}]}`,
		"no steps":      `{"protocol":"toy","provenance":{"kind":"synthetic","notes":"x"},"steps":[]}`,
		"bad mode":      `{"protocol":"toy","provenance":{"kind":"synthetic","notes":"x"},"steps":[{"mode":"x","input":"00"}]}`,
		"bad error":     `{"protocol":"toy","provenance":{"kind":"synthetic","notes":"x"},"steps":[{"input":"00","expect":{"error":"zzz"}}]}`,
		"unknown field": `{"protocol":"toy","provenance":{"kind":"synthetic","notes":"x"},"steps":[{"input":"00"}],"zzz":1}`,
		"encode no cmd": `{"protocol":"toy","provenance":{"kind":"synthetic","notes":"x"},"steps":[{"mode":"encode"}]}`,
	}
	for name, body := range cases {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestExecuteTimeoutAndPanic(t *testing.T) {
	f := &File{Protocol: "toy"}
	s := NewSession(toy{}.Manifest(), "tcp")
	out := Execute(panicky{}, s, f, Step{Input: "aa"})
	if out.Err == nil || !strings.Contains(out.Err.Error(), "panic") {
		t.Fatalf("panic not captured: %v", out.Err)
	}
}

type panicky struct{ toy }

func (panicky) Decode([]byte, *protocol.Session) (*protocol.Result, error) { panic("boom") }

// httpToy exercises the http mode.
type httpToy struct{}

func (httpToy) Manifest() protocol.Manifest {
	return protocol.Manifest{ID: "htoy", Transports: []protocol.Transport{protocol.HTTP}, Status: protocol.StatusImplemented, Auth: "id-in-request"}
}
func (httpToy) DecodeHTTP(r *http.Request, s *protocol.Session) (*protocol.Result, error) {
	id := r.URL.Query().Get("id")
	if id == "" {
		return nil, protocol.ErrNotIdentified
	}
	return &protocol.Result{Positions: []protocol.Position{{UniqueID: id, FixTime: time.Unix(1, 0)}}}, nil
}
func (httpToy) RespondHTTP(w http.ResponseWriter, _ *protocol.Result, err error) {
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func TestHTTPMode(t *testing.T) {
	f, err := Parse([]byte(`{"protocol":"htoy","transport":"http","provenance":{"kind":"synthetic","notes":"x"},"steps":[
	  {"http":{"url":"/?id=7"},"expect":{"httpStatus":200,"positions":[{"checks":"none","uniqueId":"7"}]}},
	  {"http":{"url":"/"},"expect":{"httpStatus":400}},
	  {"http":{"url":"/"},"expect":{"error":"notidentified","httpStatus":400}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	RunFile(t, httpToy{}, f)
}
