// Package groupctest holds the shared fixture plumbing of the group C
// adapter tests (TrackCore-authored, test-only; kept out of package groupc
// so production adapters do not link the testing helpers).
package groupctest

// Shared fixture plumbing for the group C adapter tests (not used at
// runtime). It applies reviewed per-step adjustments to upstream fixtures
// and adds stream-parity checks for delimiter framed text protocols.

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/protocoltest"
)

// Kit configures fixture runs for one adapter.
type Kit struct {
	// Dir is the fixture directory.
	Dir string
	// Unframed reports upstream decoder vectors that are not complete
	// stream frames because the upstream frame decoder strips the delimiter
	// (or the vector is a frame decoder output). Such steps keep full
	// decode verification; only the Frame(input)==len(input) assertion is
	// disabled. nil = every vector must be a complete frame.
	Unframed func(in []byte) bool
	// NoFrameCheck lists additional reviewed "<file>:<line>" steps whose
	// frame check is disabled, with the reason.
	NoFrameCheck map[string]string
	// Skip lists reviewed "<file>:<line>" differences (step skipped).
	Skip map[string]string
	// SessionOptions presets protocol options per fixture file name, for
	// upstream test state the extractor cannot express (e.g. a constructor
	// flag equivalent to a protocol option). Each entry is a reviewed mapping.
	SessionOptions map[string]map[string]string
	// AdapterFor overrides the adapter for a fixture file name (an upstream
	// test constructing the class with different arguments, e.g. a fixed
	// encoder clock). Each entry is a reviewed mapping.
	AdapterFor map[string]any
	// StreamExempt reports vectors that cannot be carried by the TCP framing at
	// all (e.g. containing the delimiter); StreamParity skips them.
	StreamExempt func(in []byte) bool
}

// Load returns the fixtures with the reviewed adjustments applied.
func (k Kit) Load(t testing.TB) []*protocoltest.File {
	t.Helper()
	files, err := protocoltest.Load(k.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		base := filepath.Base(f.Path())
		if opts, ok := k.SessionOptions[base]; ok {
			if f.Session.Options == nil {
				f.Session.Options = map[string]string{}
			}
			for key, v := range opts {
				f.Session.Options[key] = v
			}
		}
		for i := range f.Steps {
			st := &f.Steps[i]
			key := fmt.Sprintf("%s:%d", base, st.Line)
			if r, ok := k.Skip[key]; ok && st.Line > 0 && st.Skip == "" {
				st.Skip = r
			}
			off := false
			if _, ok := k.NoFrameCheck[key]; ok && st.Line > 0 {
				st.FrameCheck = &off
				continue
			}
			if k.Unframed != nil && f.FrameCheck && (st.Mode == "" || st.Mode == "decode") && st.FrameCheck == nil {
				if in, err := Input(st); err == nil && k.Unframed(in) {
					st.FrameCheck = &off
				}
			}
		}
	}
	return files
}

// Run runs every fixture file as a subtest.
func (k Kit) Run(t *testing.T, a any) {
	t.Helper()
	files := k.Load(t)
	if len(files) == 0 {
		t.Fatalf("no fixtures in %s", k.Dir)
	}
	for _, f := range files {
		f := f
		ad := a
		if o, ok := k.AdapterFor[filepath.Base(f.Path())]; ok {
			ad = o
		}
		t.Run(strings.TrimSuffix(filepath.Base(f.Path()), ".json"), func(t *testing.T) {
			protocoltest.RunFile(t, ad, f)
		})
	}
}

// ReviewedCopy writes the adjusted fixtures to a temporary directory (for
// protocoltest.FramingInvariants).
func (k Kit) ReviewedCopy(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range k.Load(t) {
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(f.Path())), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Input returns the raw bytes of a step (text is ISO-8859-1).
func Input(st *protocoltest.Step) ([]byte, error) {
	if st.Text != "" {
		b := make([]byte, 0, len(st.Text))
		for _, r := range st.Text {
			if r > 0xff {
				return nil, errors.New("text input is not ISO-8859-1")
			}
			b = append(b, byte(r))
		}
		return b, nil
	}
	if len(st.Chunks) > 0 {
		return nil, errors.New("chunked input")
	}
	return hex.DecodeString(st.Input)
}

// StreamParity feeds every successful decode step of the TCP fixtures,
// terminated by terminate(input) when it is not already a complete frame,
// through Frame like the gateway and checks that exactly one frame covering
// the whole terminated input is produced and that decoding it yields the
// position count the upstream vector expects. It proves the delimiter strip
// performed for stream frames is equivalent to upstream's frame decoder.
func StreamParity(t *testing.T, a protocol.Adapter, k Kit, terminate func([]byte) []byte) {
	t.Helper()
	m := a.Manifest()
	checked := 0
	for _, f := range k.Load(t) {
		if f.Transport != "" && f.Transport != string(protocol.TCP) {
			continue
		}
		f := f
		t.Run(strings.TrimSuffix(filepath.Base(f.Path()), ".json"), func(t *testing.T) {
			s := protocoltest.NewSession(m, "tcp")
			applyPreset(s, &f.Session)
			for i := range f.Steps {
				st := &f.Steps[i]
				if st.Session != nil {
					applyPreset(s, st.Session)
				}
				if (st.Mode != "" && st.Mode != "decode") || st.Expect.Error != "" || st.Skip != "" {
					continue
				}
				in, err := Input(st)
				if err != nil {
					continue
				}
				if k.StreamExempt != nil && k.StreamExempt(in) {
					continue
				}
				if k.Unframed != nil && k.Unframed(in) {
					in = terminate(in)
				}
				// exactly one frame; any other bytes (line breaks) are skipped
				frames, consumed, ferr := framing.Split(a, in, s, m.MaxFrame)
				if ferr != nil || consumed != len(in) || len(frames) != 1 {
					t.Fatalf("step %d (line %d): %d frames, consumed %d of %d, err %v", i, st.Line, len(frames), consumed, len(in), ferr)
				}
				res, derr := a.Decode(frames[0], s)
				got := 0
				if derr == nil && res != nil {
					if res.Identify != "" {
						s.UniqueID = res.Identify
					}
					for _, p := range res.Positions {
						if s.UniqueID != "" || p.UniqueID != "" {
							got++
						}
					}
				} else if derr != nil && !errors.Is(derr, protocol.ErrNotIdentified) {
					t.Fatalf("step %d (line %d): decode error %v", i, st.Line, derr)
				}
				if got != len(st.Expect.Positions) {
					t.Fatalf("step %d (line %d): %d positions, expected %d", i, st.Line, got, len(st.Expect.Positions))
				}
				checked++
			}
		})
	}
	if checked == 0 {
		t.Skip("no stream-checkable steps")
	}
}

func applyPreset(s *protocol.Session, p *protocoltest.Preset) {
	if p == nil {
		return
	}
	if p.UniqueID != "" {
		s.UniqueID = p.UniqueID
	}
	if p.Model != nil {
		s.Model = *p.Model
	}
	for k, v := range p.Options {
		if s.Options == nil {
			s.Options = map[string]string{}
		}
		s.Options[k] = v
	}
	for k, v := range p.Values {
		s.SetValue(k, v)
	}
}

// CheckRobustArrival runs the protocoltest robustness invariants except the
// byte-by-byte framing equivalence, for adapters whose upstream framing
// legitimately depends on arrival (discard thresholds, first-frame state):
// no panics, frame lengths within the buffer and MaxFrame, valid skips,
// bounded responses and robust decoding of arbitrary input on fresh and
// identified sessions, for every declared transport.
func CheckRobustArrival(t testing.TB, a protocol.Adapter, data []byte) {
	t.Helper()
	m := a.Manifest()
	max := m.MaxFrame
	if max <= 0 {
		max = protocoltest.DefaultMaxFrame
	}
	check := func(res *protocol.Result, err error) {
		if err != nil || res == nil {
			return
		}
		for _, r := range res.Responses {
			if len(r) > max {
				t.Fatalf("response of %d bytes exceeds %d", len(r), max)
			}
		}
	}
	for _, tr := range m.Transports {
		s := protocoltest.NewSession(m, string(tr))
		if tr == protocol.UDP {
			check(a.Decode(data, s))
			continue
		}
		consumed := 0
		for consumed < len(data) {
			buf := data[consumed:]
			n, err := a.Frame(buf, s)
			var se *protocol.SkipError
			if errors.As(err, &se) {
				if se.N <= 0 || se.N > len(buf) {
					t.Fatalf("invalid skip %d of %d", se.N, len(buf))
				}
				consumed += se.N
				continue
			}
			if err != nil {
				break
			}
			if n <= 0 || n > len(buf) || n > max {
				t.Fatalf("Frame returned %d for %d buffered bytes (max %d)", n, len(buf), max)
			}
			check(a.Decode(buf[:n], s))
			consumed += n
		}
		id := protocoltest.NewSession(m, string(tr))
		id.UniqueID = "123456789012345"
		check(a.Decode(data, id))
		check(a.Decode(data, protocoltest.NewSession(m, string(tr))))
	}
}

// NewTestSession returns a deterministic TCP fixture session.
func NewTestSession(m protocol.Manifest) *protocol.Session {
	return protocoltest.NewSession(m, string(protocol.TCP))
}
