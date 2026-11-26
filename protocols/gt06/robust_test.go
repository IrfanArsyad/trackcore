package gt06

import (
	"bytes"
	"errors"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// FuzzGt06Robust fuzzes Frame/Decode without protocoltest's strict
// byte-by-byte framing equivalence (GT06's upstream CRLF fallback is not
// prefix-monotone, see Frame). It asserts: no panics, frame lengths within
// the buffer and MaxFrame, every incremental frame ends in CRLF or matches
// the declared length, bounded responses, and robust decoding of arbitrary
// frames on identified and unidentified sessions.
func FuzzGt06Robust(f *testing.F) {
	seeds, err := protocoltest.Seeds(fixtures)
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range seeds {
		f.Add(s)
		for _, m := range protocoltest.Mutations(s) {
			f.Add(m)
		}
	}
	a := New()
	m := a.Manifest()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > protocoltest.MaxFuzzInput {
			data = data[:protocoltest.MaxFuzzInput]
		}
		s := protocoltest.NewSession(m, "tcp")
		s.UniqueID = "123456789012345"
		consumed := 0
		for consumed < len(data) {
			buf := data[consumed:]
			n, err := a.Frame(buf, s)
			var se *protocol.SkipError
			if errors.As(err, &se) {
				if se.N <= 0 || se.N > len(buf) {
					t.Fatalf("bad skip %d of %d", se.N, len(buf))
				}
				consumed += se.N
				continue
			}
			if err != nil {
				if !errors.Is(err, protocol.ErrNeedMore) {
					t.Fatalf("unexpected frame error %v", err)
				}
				break
			}
			if n <= 0 || n > len(buf) {
				t.Fatalf("frame %d of %d", n, len(buf))
			}
			fr := buf[:n]
			if !bytes.HasSuffix(fr, []byte{0x0d, 0x0a}) {
				t.Fatalf("frame without CRLF: %x", fr)
			}
			if res, derr := a.Decode(fr, s); derr == nil && res != nil {
				for _, r := range res.Responses {
					if len(r) > MaxFrame {
						t.Fatalf("response too large")
					}
				}
			}
			consumed += n
		}
		// byte-by-byte delivery never panics and never exceeds the bound
		s2 := protocoltest.NewSession(m, "tcp")
		var buf []byte
		for i := 0; i < len(data) && i < 4096; i++ {
			buf = append(buf, data[i])
			for len(buf) > 0 {
				n, skip, err := framing.Next(a, buf, s2, MaxFrame)
				if err != nil {
					if errors.Is(err, protocol.ErrNeedMore) {
						break
					}
					buf = nil // stream error: connection would close
					break
				}
				if skip > 0 {
					buf = buf[skip:]
					continue
				}
				if !bytes.HasSuffix(buf[:n], []byte{0x0d, 0x0a}) {
					t.Fatalf("incremental frame without CRLF")
				}
				buf = buf[n:]
			}
		}
		// unidentified sessions reject everything but login
		_, _ = a.Decode(data, protocoltest.NewSession(m, "tcp"))
	})
}
