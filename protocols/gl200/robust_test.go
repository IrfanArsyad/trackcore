package gl200

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// robustInputs are hand-picked hostile inputs: truncations of every message
// family, huge counts, deep masks and delimiter edge cases.
var robustInputs = []string{
	"",
	"$",
	"\x00",
	"+",
	"+ACK",
	"+ACK:",
	"+ACK:GTHBD",
	"+ACK:GTHBD,",
	"+RESP:GTFRI,02010C,867844001274144,,0,0,2147483647,1,1,1,1,1,1,1,1,1,1,1,1$",
	"+RESP:GTERI,060100,867844001274144,,FFFFFFFF,0,0,1,1,1,1,1,1.000000,1.000000,20200101000000,,,,,,,,,,,,,,,,,,,,,20200101000000,0001$",
	"+RESP:GTCAN,060100,867844001274144,,0,0,FFFFFFFF,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,,20200101000000,0001$",
	"+RESP:GTCAN,F10100,867844001274144,,0,0,7FFFFFFFFFFFFFFF,FFFFFFFF,FFFFFFFF$",
	"+RESP:GTINF,060100,867844001274144,,,,,,,,,,,,,,,,,,,,$",
	"+RESP:GTGSM,060100,867844001274144,STR,20200101000000,0001$",
	"+RESP:GTLBS,060100,867844001274144,,,,1,,,,,,,,,20200101000000,0001$",
	"+RESP:GTWIF,060100,867844001274144,,1,aabbccddeeff,-50,,,,,,,,50,20200101000000,0001$",
	"+RESP:GTDTT,060100,867844001274144,,,,1,3,abc,20200101000000,0001$",
	"+RESP:GTBAA,060100,867844001274144,,1,1,1,1,003F,,,,,,,,,,,,,,20200101000000,0001$",
	"+RESP:GTSTT,060100,867844001274144,,1.000000,1.000000,1.000000,1.000000$",
	"+RESP:GT\xff\xfe\xfd,060100,867844001274144\xff,,0$",
	"+BUFF:GTVER,060100,867844001274144,,GL200,0101,0101,20200101000000,0001$",
	"+RESP:GTFRI,,867844001274144,,0,0,1$",
	"+RESP:GTFRI,0,867844001274144,,0,0,1$",
}

func TestRobustInputs(t *testing.T) {
	a := New()
	m := a.Manifest()
	for _, in := range robustInputs {
		protocoltest.CheckRobust(t, a, m, []byte(in))
		for _, tr := range []protocol.Transport{protocol.TCP, protocol.UDP} {
			s := protocoltest.NewSession(m, string(tr))
			s.Model = "GV350CEU"
			_, _ = a.Decode([]byte(in), s)
		}
	}
	// binary frames with every header and hostile lengths
	for _, h := range []string{"+RSP", "+BSP", "+EVT", "+BVT", "+INF", "+BNF", "+HBD", "+CRD", "+BRD", "+LGN", "+ACK"} {
		for _, typ := range []byte{0, 3, 8, 100, 6, 45, 7, 10, 0xff} {
			b := append([]byte(h), typ, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)
			b = append(b, bytes.Repeat([]byte{0xff}, 80)...)
			protocoltest.CheckRobust(t, a, m, b)
		}
	}
	protocoltest.CheckRobust(t, a, m, append([]byte{0x2b, 0x00, 0xff, 0xff, 0x80}, bytes.Repeat([]byte{0xff}, 300)...))
}

func TestDecodeNeverPanicsOnTruncations(t *testing.T) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	a := New()
	m := a.Manifest()
	for _, sd := range seeds {
		if len(sd) > 2048 {
			continue // oversize buffer seed: covered by the framing fixtures
		}
		// every prefix on TCP; UDP (only the '$' stripping differs) every 4th
		for n := 0; n <= len(sd); n++ {
			trs := []string{"tcp"}
			if n%4 == 0 {
				trs = append(trs, "udp")
			}
			for _, tr := range trs {
				s := protocoltest.NewSession(m, tr)
				res, derr := a.Decode(sd[:n], s)
				if derr != nil && !errors.Is(derr, protocol.ErrInvalidFrame) {
					t.Fatalf("unexpected error class %v", derr)
				}
				if derr == nil && res == nil {
					t.Fatalf("nil result without error")
				}
			}
		}
	}
}

func TestFrameUDPWholeDatagram(t *testing.T) {
	a := New()
	s := protocoltest.NewSession(a.Manifest(), "udp")
	n, err := a.Frame([]byte("+RESP:GTFRI,1"), s)
	if err != nil || n != 13 {
		t.Fatalf("udp frame %d %v", n, err)
	}
}

// FuzzGl200Robust fuzzes Frame/Decode on identified sessions with every
// model variant branch reachable, asserting no panics, frames within the
// buffer and MaxFrame, frames ending in a delimiter or matching the binary
// length, and bounded responses.
func FuzzGl200Robust(f *testing.F) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range seeds {
		f.Add(s, uint8(0))
		for _, m := range protocoltest.Mutations(s) {
			f.Add(m, uint8(1))
		}
	}
	for _, s := range robustInputs {
		f.Add([]byte(s), uint8(2))
	}
	models := []string{"", "GL200", "GV500", "GV350M", "GV310LAU", "GV350CEU", "GV355CEU", "GL320M", "GL53MG", "GT500",
		"GT501", "ATWG7", "ATPLUS", "GV600M", "GV50M", "GL500", "CV200", "GV200"}
	a := New()
	m := a.Manifest()
	f.Fuzz(func(t *testing.T, data []byte, model uint8) {
		if len(data) > protocoltest.MaxFuzzInput {
			data = data[:protocoltest.MaxFuzzInput]
		}
		s := protocoltest.NewSession(m, "tcp")
		s.Model = models[int(model)%len(models)]
		s.Options = map[string]string{"ack": "true"}
		var buf []byte
		for i := 0; i < len(data); i += 7 {
			end := i + 7
			if end > len(data) {
				end = len(data)
			}
			buf = append(buf, data[i:end]...)
			for len(buf) > 0 {
				n, skip, err := framing.Next(a, buf, s, MaxFrame)
				if err != nil {
					if !errors.Is(err, protocol.ErrNeedMore) {
						buf = nil // stream error: connection would close
					}
					break
				}
				if skip > 0 {
					buf = buf[skip:]
					continue
				}
				fr := buf[:n]
				if !frameIsBinary(buf) && fr[n-1] != '$' && fr[n-1] != 0 { // frame decoder decides on the buffer
					t.Fatalf("text frame without delimiter: %q", fr)
				}
				res, derr := a.Decode(fr, s)
				if derr == nil {
					for _, r := range res.Responses {
						if len(r) > MaxFrame {
							t.Fatalf("response too large")
						}
					}
				} else if !errors.Is(derr, protocol.ErrInvalidFrame) {
					t.Fatalf("unexpected error %v", derr)
				}
				buf = buf[n:]
			}
		}
		u := protocoltest.NewSession(m, "udp")
		u.Model = s.Model
		_, _ = a.Decode(data, u)
		_, _ = a.Decode([]byte(strings.ToUpper(string(data))), u)
	})
}
