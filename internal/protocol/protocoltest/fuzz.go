package protocoltest

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math/rand"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// MaxFuzzInput bounds fuzz inputs processed by the harness.
const MaxFuzzInput = 64 << 10

// Seeds returns the binary inputs of all decode/stream/frame steps of the
// fixtures in dir (seed corpus for fuzzing).
func Seeds(dir string) ([][]byte, error) {
	files, err := Load(dir)
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for _, f := range files {
		for _, st := range f.Steps {
			switch st.mode() {
			case "decode", "stream", "frame":
				if b, err := stepInput(st); err == nil && len(b) > 0 {
					out = append(out, b)
				}
			}
		}
	}
	return out, nil
}

// Mutations returns malformed variants of a valid frame used as additional
// seeds and by the simulator: truncations, single-bit flips, corrupted
// length/checksum bytes, duplicated and zero-filled frames.
func Mutations(frame []byte) [][]byte {
	if len(frame) == 0 {
		return nil
	}
	var out [][]byte
	for _, n := range []int{1, len(frame) / 2, len(frame) - 1} {
		if n > 0 && n < len(frame) {
			out = append(out, append([]byte(nil), frame[:n]...))
		}
	}
	for _, i := range []int{0, 1, 2, 3, len(frame) / 2, len(frame) - 3, len(frame) - 1} {
		if i >= 0 && i < len(frame) {
			c := append([]byte(nil), frame...)
			c[i] ^= 0xff
			out = append(out, c)
		}
	}
	big := append([]byte(nil), frame...)
	if len(big) > 3 {
		big[2], big[3] = 0xff, 0xff
	}
	out = append(out, big)
	out = append(out, append(append([]byte(nil), frame...), frame...))
	out = append(out, make([]byte, len(frame)))
	return out
}

// FuzzAdapter registers fixture seeds (plus mutations) and fuzzes Frame and
// Decode with fresh sessions: no panics, frame lengths within bounds,
// responses bounded, and incremental (byte-by-byte) framing equivalent to
// whole-buffer framing. Run with `go test -fuzz=FuzzX`; without -fuzz the
// seed corpus runs as a normal test.
func FuzzAdapter(f *testing.F, a protocol.Adapter, dir string) {
	FuzzAdapterWith(f, a, dir, FuzzOptions{})
}

// FuzzOptions tune FuzzAdapterWith.
type FuzzOptions struct {
	// SkipIncrementalEquivalence disables the byte-by-byte versus
	// whole-buffer framing equivalence check for protocols whose upstream
	// framing legitimately depends on arrival (e.g. delimiter fallbacks).
	// Panic, bound and decode checks still run.
	SkipIncrementalEquivalence bool
}

// FuzzAdapterWith is FuzzAdapter with options.
func FuzzAdapterWith(f *testing.F, a protocol.Adapter, dir string, o FuzzOptions) {
	seeds, err := Seeds(dir)
	if err != nil {
		f.Fatalf("seeds: %v", err)
	}
	for _, s := range seeds {
		f.Add(s)
		for _, m := range Mutations(s) {
			f.Add(m)
		}
	}
	f.Add([]byte{})
	m := a.Manifest()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > MaxFuzzInput {
			data = data[:MaxFuzzInput]
		}
		checkRobust(t, a, m, data, o)
	})
}

// CheckRobust runs the robustness invariants on one input.
func CheckRobust(t testing.TB, a protocol.Adapter, m protocol.Manifest, data []byte) {
	t.Helper()
	checkRobust(t, a, m, data, FuzzOptions{})
}

func checkRobust(t testing.TB, a protocol.Adapter, m protocol.Manifest, data []byte, o FuzzOptions) {
	t.Helper()
	max := m.MaxFrame
	if max <= 0 {
		max = DefaultMaxFrame
	}
	for _, tr := range m.Transports {
		if tr != protocol.TCP && tr != protocol.UDP {
			continue
		}
		s := NewSession(m, string(tr))
		if tr == protocol.UDP {
			// datagrams are decoded whole
			res, err := a.Decode(data, s)
			checkResult(t, m, res, err)
			continue
		}
		frames, consumed, err := splitStrict(t, a, data, s, max)
		if consumed > len(data) {
			t.Fatalf("consumed %d of %d", consumed, len(data))
		}
		for _, fr := range frames {
			res, derr := a.Decode(fr, s)
			checkResult(t, m, res, derr)
		}
		if !o.SkipIncrementalEquivalence && (err == nil || errors.Is(err, protocol.ErrNeedMore)) && len(data) <= 2048 {
			inc := incrementalFrames(t, a, m, data, max)
			if !equalFrames(frames, inc) {
				t.Fatalf("incremental framing differs: whole=%d frames, byte-by-byte=%d frames", len(frames), len(inc))
			}
		}
		// direct decode of arbitrary bytes must not panic either
		res, derr := a.Decode(data, NewSession(m, string(tr)))
		checkResult(t, m, res, derr)
	}
}

func splitStrict(t testing.TB, a protocol.Adapter, data []byte, s *protocol.Session, max int) ([][]byte, int, error) {
	var frames [][]byte
	consumed := 0
	for consumed < len(data) {
		buf := data[consumed:]
		n, err := a.Frame(buf, s) // no recover: panics fail the fuzz run
		var se *protocol.SkipError
		switch {
		case errors.As(err, &se):
			if se.N <= 0 || se.N > len(buf) {
				t.Fatalf("invalid skip %d of %d", se.N, len(buf))
			}
			consumed += se.N
			continue
		case err != nil:
			return frames, consumed, err
		}
		if n <= 0 || n > len(buf) {
			t.Fatalf("Frame returned %d for %d buffered bytes", n, len(buf))
		}
		if n > max {
			t.Fatalf("Frame returned %d > max %d", n, max)
		}
		frames = append(frames, buf[:n])
		consumed += n
	}
	return frames, consumed, nil
}

func incrementalFrames(t testing.TB, a protocol.Adapter, m protocol.Manifest, data []byte, max int) [][]byte {
	s := NewSession(m, string(protocol.TCP))
	var frames [][]byte
	var buf []byte
	for i := 0; i < len(data); i++ {
		buf = append(buf, data[i])
		for len(buf) > 0 {
			n, skip, err := framing.Next(a, buf, s, max)
			if err != nil {
				if errors.Is(err, protocol.ErrNeedMore) {
					break
				}
				return frames // stream error: stop comparing here
			}
			if skip > 0 {
				buf = buf[skip:]
				continue
			}
			frames = append(frames, append([]byte(nil), buf[:n]...))
			buf = buf[n:]
		}
	}
	return frames
}

func equalFrames(a, b [][]byte) bool {
	if len(a) != len(b) {
		// byte-by-byte framing may legitimately stop earlier on a stream
		// error; compare the common prefix only in that case
		if len(b) > len(a) {
			return false
		}
	}
	for i := range b {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

func checkResult(t testing.TB, m protocol.Manifest, res *protocol.Result, err error) {
	t.Helper()
	if err != nil || res == nil {
		return
	}
	limit := m.MaxFrame
	if limit <= 0 {
		limit = DefaultMaxFrame
	}
	for _, r := range res.Responses {
		if len(r) > limit {
			t.Fatalf("response of %d bytes exceeds %d", len(r), limit)
		}
	}
	if len(res.Positions) > 100000 {
		t.Fatalf("unbounded positions: %d", len(res.Positions))
	}
}

// FuzzHTTPAdapter fuzzes DecodeHTTP with seeds from http fixture steps:
// the fuzzer mutates the request target and body.
func FuzzHTTPAdapter(f *testing.F, a protocol.HTTPAdapter, dir string) {
	files, err := Load(dir)
	if err != nil {
		f.Fatalf("seeds: %v", err)
	}
	for _, fl := range files {
		for _, st := range fl.Steps {
			if st.HTTP != nil {
				body := []byte(st.HTTP.Body)
				if st.HTTP.BodyHex != "" {
					body, _ = hex.DecodeString(st.HTTP.BodyHex)
				}
				f.Add(st.HTTP.URL, st.HTTP.Headers["Content-Type"], body)
			}
		}
	}
	f.Add("/?id=1", "", []byte{})
	m := a.Manifest()
	f.Fuzz(func(t *testing.T, target, contentType string, body []byte) {
		if len(body) > MaxFuzzInput {
			body = body[:MaxFuzzInput]
		}
		target = sanitizeTarget(target)
		u, perr := url.ParseRequestURI(target)
		if perr != nil {
			return // not a request target a server could receive
		}
		req := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		req.URL = u
		req.RequestURI = target
		if contentType != "" && !strings.ContainsAny(contentType, "\r\n") {
			req.Header.Set("Content-Type", contentType)
		}
		s := NewSession(m, string(protocol.HTTP))
		res, err := a.DecodeHTTP(req, s)
		rec := httptest.NewRecorder()
		a.RespondHTTP(rec, res, err)
		if rec.Code < 100 || rec.Code > 599 {
			t.Fatalf("invalid status %d", rec.Code)
		}
	})
}

func sanitizeTarget(s string) string {
	var b strings.Builder
	b.WriteByte('/')
	for _, r := range s {
		if r > 0x20 && r < 0x7f && r != '#' {
			b.WriteRune(r)
		}
		if b.Len() > 4096 {
			break
		}
	}
	out := b.String()
	if strings.HasPrefix(out, "//") {
		out = "/" + strings.TrimLeft(out, "/")
	}
	return out
}

// FramingInvariants checks, for a stream adapter, that the decode-step
// inputs of every fixture in dir (frames that pass the frame check) are
// reassembled identically when coalesced into one buffer, fed byte-by-byte
// and fed in random chunks (TCP fragmentation/coalescing parity).
func FramingInvariants(t *testing.T, a protocol.Adapter, dir string) {
	t.Helper()
	files, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := a.Manifest()
	max := m.MaxFrame
	if max <= 0 {
		max = DefaultMaxFrame
	}
	rng := rand.New(rand.NewSource(42))
	checked := 0
	for _, f := range files {
		if f.Transport == string(protocol.UDP) || f.Transport == string(protocol.HTTP) {
			continue
		}
		var frames [][]byte
		for _, st := range f.Steps {
			if st.mode() != "decode" || !checkFrame(f, st, nil) || st.Expect.Error != "" || st.Skip != "" {
				continue
			}
			if b, err := stepInput(st); err == nil {
				frames = append(frames, b)
			}
		}
		if len(frames) == 0 {
			continue
		}
		checked++
		all := bytes.Join(frames, nil)
		name := filepathBase(f.path)
		t.Run(name, func(t *testing.T) {
			got, consumed, err := framing.Split(a, all, NewSession(m, "tcp"), max)
			if err != nil || consumed != len(all) {
				t.Fatalf("coalesced: consumed %d/%d err %v", consumed, len(all), err)
			}
			if !equalExact(frames, got) {
				t.Fatalf("coalesced: %d frames, expected %d", len(got), len(frames))
			}
			for _, mode := range []string{"bytes", "random"} {
				s := NewSession(m, "tcp")
				var buf []byte
				var out [][]byte
				for i := 0; i < len(all); {
					step := 1
					if mode == "random" {
						step = 1 + rng.Intn(64)
					}
					if i+step > len(all) {
						step = len(all) - i
					}
					buf = append(buf, all[i:i+step]...)
					i += step
					for len(buf) > 0 {
						n, skip, err := framing.Next(a, buf, s, max)
						if errors.Is(err, protocol.ErrNeedMore) {
							break
						}
						if err != nil {
							t.Fatalf("%s: framing error after %d frames: %v", mode, len(out), err)
						}
						if skip > 0 {
							buf = buf[skip:]
							continue
						}
						out = append(out, append([]byte(nil), buf[:n]...))
						buf = buf[n:]
					}
				}
				if len(buf) != 0 || !equalExact(frames, out) {
					t.Fatalf("%s: got %d frames (remainder %d), expected %d", mode, len(out), len(buf), len(frames))
				}
			}
		})
	}
	if checked == 0 {
		t.Skip("no frame-checked fixtures")
	}
}

func equalExact(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

// Hex is a fixture helper rendering bytes as lower-case hex.
func Hex(b []byte) string { return hex.EncodeToString(b) }

// MustUnhex decodes hex or fails the test.
func MustUnhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatalf("hex: %v", err)
	}
	return b
}
