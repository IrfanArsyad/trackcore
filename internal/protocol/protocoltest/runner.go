package protocoltest

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
)

// FixedNow is the default session clock for fixtures (deterministic; after
// all upstream vectors so "now"-relative defaults stay plausible).
var FixedNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// StepTimeout bounds a single decode/encode call; a slower adapter fails
// (catches pathological loops on malformed input).
const StepTimeout = 5 * time.Second

// DefaultMaxFrame is used when neither the adapter nor the caller bounds frames.
const DefaultMaxFrame = 64 << 10

// Outcome is the aggregated result of one step (exposed for tools).
type Outcome struct {
	Err            error
	Positions      []protocol.Position
	Responses      [][]byte
	Identify       string
	CommandResults []protocol.CommandResult
	Media          int
	Close          bool
	AckPolicy      protocol.AckPolicy
	Frames         [][]byte
	Remainder      []byte
	Output         []byte
	HTTPStatus     int
	HTTPBody       string
}

// RunOptions tune RunFixturesWith.
type RunOptions struct {
	// Skip maps "<fixture file name>:<step line>" (or "<file>:#<step index>")
	// to a reviewed reason; matching steps are skipped and reported. Adapters
	// with skipped upstream steps must have manifest status "partial".
	Skip map[string]string
	// NoFrameCheck disables only the Frame(input)==len(input) assertion for
	// matching steps (same keys as Skip) whose upstream vector is fed to the
	// decoder without its frame decoder; decoding is still verified.
	NoFrameCheck map[string]string
}

// RunFixtures loads every fixture under dir and runs it against adapter
// (protocol.Adapter and/or protocol.HTTPAdapter). Each file is a subtest;
// each step a nested subtest named "<index>_L<line>".
func RunFixtures(t *testing.T, adapter any, dir string) {
	t.Helper()
	RunFixturesWith(t, adapter, dir, RunOptions{})
}

// RunFixturesWith is RunFixtures with options.
func RunFixturesWith(t *testing.T, adapter any, dir string, o RunOptions) {
	t.Helper()
	files, err := Load(dir)
	if err != nil {
		t.Fatalf("load fixtures: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no fixtures in %s", dir)
	}
	for _, f := range files {
		f := f
		name := strings.TrimSuffix(filepathBase(f.path), ".json")
		t.Run(name, func(t *testing.T) { runFile(t, adapter, f, o) })
	}
}

func filepathBase(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// RunFile runs one fixture scenario with a shared session.
func RunFile(t *testing.T, adapter any, f *File) { runFile(t, adapter, f, RunOptions{}) }

func runFile(t *testing.T, adapter any, f *File, o RunOptions) {
	t.Helper()
	m, ok := manifestOf(adapter)
	if !ok {
		t.Fatalf("adapter %T implements neither protocol.Adapter nor protocol.HTTPAdapter", adapter)
	}
	if f.Protocol != m.ID {
		t.Fatalf("fixture protocol %q does not match adapter %q", f.Protocol, m.ID)
	}
	s := NewSession(m, f.Transport)
	applyPreset(s, &f.Session)
	for i, st := range f.Steps {
		st := st
		name := fmt.Sprintf("%03d", i)
		if st.Line > 0 {
			name += fmt.Sprintf("_L%d", st.Line)
		}
		if st.Name != "" {
			name += "_" + st.Name
		}
		t.Run(name, func(t *testing.T) {
			if st.Session != nil {
				applyPreset(s, st.Session)
			}
			if st.Skip != "" {
				t.Skip("reviewed difference: " + st.Skip)
			}
			base := filepathBase(f.path)
			if r, ok := o.Skip[fmt.Sprintf("%s:%d", base, st.Line)]; ok && st.Line > 0 {
				t.Skip("reviewed difference: " + r)
			}
			if r, ok := o.Skip[fmt.Sprintf("%s:#%d", base, i)]; ok {
				t.Skip("reviewed difference: " + r)
			}
			if _, ok := o.NoFrameCheck[fmt.Sprintf("%s:%d", base, st.Line)]; ok && st.Line > 0 {
				off := false
				st.FrameCheck = &off
			}
			if _, ok := o.NoFrameCheck[fmt.Sprintf("%s:#%d", base, i)]; ok {
				off := false
				st.FrameCheck = &off
			}
			out := Execute(adapter, s, f, st)
			Check(t, m, f, st, out)
		})
	}
}

// NewSession returns a deterministic fixture session.
func NewSession(m protocol.Manifest, transport string) *protocol.Session {
	tr := protocol.Transport(transport)
	if tr == "" && len(m.Transports) > 0 {
		tr = m.Transports[0]
	}
	remote := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 10), Port: 40000}
	s := protocol.NewSession(m.ID, tr, remote)
	s.Now = func() time.Time { return FixedNow }
	return s
}

func applyPreset(s *protocol.Session, p *Preset) {
	if p == nil {
		return
	}
	if p.UniqueID != "" {
		s.UniqueID = p.UniqueID
	}
	if p.Model != nil {
		s.Model = *p.Model
	}
	if len(p.Options) > 0 {
		if s.Options == nil {
			s.Options = map[string]string{}
		}
		for k, v := range p.Options {
			s.Options[k] = v
		}
	}
	for k, v := range p.Values {
		s.SetValue(k, normalizeJSON(v))
	}
}

func manifestOf(a any) (protocol.Manifest, bool) {
	if sa, ok := a.(protocol.Adapter); ok {
		return sa.Manifest(), true
	}
	if ha, ok := a.(protocol.HTTPAdapter); ok {
		return ha.Manifest(), true
	}
	return protocol.Manifest{}, false
}

func stepInput(st Step) ([]byte, error) {
	if st.Text != "" {
		b := make([]byte, 0, len(st.Text))
		for _, r := range st.Text {
			if r > 0xff {
				return nil, fmt.Errorf("text input is not ISO-8859-1")
			}
			b = append(b, byte(r))
		}
		return b, nil
	}
	if len(st.Chunks) > 0 {
		var all []byte
		for _, c := range st.Chunks {
			b, err := hex.DecodeString(c)
			if err != nil {
				return nil, err
			}
			all = append(all, b...)
		}
		return all, nil
	}
	return hex.DecodeString(st.Input)
}

// Execute runs one step and returns the outcome (no assertions). It is
// panic-safe: an adapter panic is returned as an error.
func Execute(adapter any, s *protocol.Session, f *File, st Step) (out Outcome) {
	defer func() {
		if p := recover(); p != nil {
			out.Err = fmt.Errorf("adapter panic: %v", p)
		}
	}()
	done := make(chan Outcome, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- Outcome{Err: fmt.Errorf("adapter panic: %v", p)}
			}
		}()
		done <- execute(adapter, s, f, st)
	}()
	select {
	case o := <-done:
		return o
	case <-time.After(StepTimeout):
		return Outcome{Err: fmt.Errorf("step exceeded %s (possible unbounded loop)", StepTimeout)}
	}
}

func execute(adapter any, s *protocol.Session, f *File, st Step) Outcome {
	var out Outcome
	switch st.mode() {
	case "http":
		ha, ok := adapter.(protocol.HTTPAdapter)
		if !ok {
			out.Err = fmt.Errorf("adapter is not an HTTPAdapter")
			return out
		}
		req, err := buildRequest(st.HTTP)
		if err != nil {
			out.Err = err
			return out
		}
		res, derr := ha.DecodeHTTP(req, s)
		rec := httptest.NewRecorder()
		ha.RespondHTTP(rec, res, derr)
		out.HTTPStatus = rec.Code
		out.HTTPBody = rec.Body.String()
		out.Err = derr
		if errors.Is(derr, protocol.ErrNotIdentified) && st.Expect.Error != "notidentified" {
			out.Err = nil
			return out
		}
		if derr == nil {
			absorb(&out, s, res)
		}
		return out
	case "encode":
		sa, ok := adapter.(protocol.Adapter)
		if !ok {
			out.Err = fmt.Errorf("adapter is not a stream Adapter")
			return out
		}
		cmd := protocol.Command{ID: "fixture", Type: st.Command.Type, TextChannel: st.Command.TextChannel,
			Attributes: map[string]any{}}
		for k, v := range st.Command.Attributes {
			cmd.Attributes[k] = normalizeJSON(v)
		}
		out.Output, out.Err = sa.Encode(cmd, s)
		return out
	}
	sa, ok := adapter.(protocol.Adapter)
	if !ok {
		out.Err = fmt.Errorf("adapter is not a stream Adapter")
		return out
	}
	in, err := stepInput(st)
	if err != nil {
		out.Err = fmt.Errorf("fixture input: %w", err)
		return out
	}
	max := sa.Manifest().MaxFrame
	if max <= 0 {
		max = DefaultMaxFrame
	}
	switch st.mode() {
	case "frame":
		frames, consumed, err := framing.Split(sa, in, s, max)
		for _, fr := range frames {
			out.Frames = append(out.Frames, append([]byte(nil), fr...))
		}
		out.Remainder = in[consumed:]
		if err != nil && !errors.Is(err, protocol.ErrNeedMore) {
			out.Err = err
		}
		return out
	case "stream":
		// feed chunk by chunk like a socket would
		chunks := [][]byte{in}
		if len(st.Chunks) > 0 {
			chunks = chunks[:0]
			for _, c := range st.Chunks {
				b, _ := hex.DecodeString(c)
				chunks = append(chunks, b)
			}
		}
		var buf []byte
		for _, c := range chunks {
			buf = append(buf, c...)
			for {
				n, skip, err := framing.Next(sa, buf, s, max)
				if errors.Is(err, protocol.ErrNeedMore) {
					break
				}
				if err != nil {
					out.Err = err
					out.Remainder = buf
					return out
				}
				if skip > 0 {
					buf = buf[skip:]
					continue
				}
				frame := buf[:n]
				out.Frames = append(out.Frames, append([]byte(nil), frame...))
				res, derr := sa.Decode(frame, s)
				buf = buf[n:]
				if derr != nil {
					if errors.Is(derr, protocol.ErrNotIdentified) && st.Expect.Error != "notidentified" {
						continue
					}
					out.Err = derr
					out.Remainder = buf
					return out
				}
				absorb(&out, s, res)
			}
		}
		out.Remainder = buf
		return out
	default: // decode
		if checkFrame(f, st, nil) && (s.Transport == protocol.TCP || s.Transport == "") {
			n, skip, ferr := framing.Next(sa, in, s, max)
			if ferr != nil || skip != 0 || n != len(in) {
				out.Err = fmt.Errorf("frame check: Frame consumed %d (skip %d, err %v) of %d bytes", n, skip, ferr, len(in))
				return out
			}
		}
		res, derr := sa.Decode(in, s)
		if derr != nil {
			if errors.Is(derr, protocol.ErrNotIdentified) && st.Expect.Error != "notidentified" {
				return out
			}
			out.Err = derr
			return out
		}
		absorb(&out, s, res)
		return out
	}
}

func checkFrame(f *File, st Step, _ *RunOptions) bool {
	if st.FrameCheck != nil {
		return *st.FrameCheck
	}
	return f.FrameCheck
}

// absorb applies gateway identity semantics and aggregates a result.
func absorb(out *Outcome, s *protocol.Session, res *protocol.Result) {
	if res == nil {
		return
	}
	if res.Identify != "" {
		out.Identify = res.Identify
		s.UniqueID = res.Identify
	}
	for _, p := range res.Positions {
		if s.UniqueID == "" && p.UniqueID == "" {
			continue // upstream: no device session -> position dropped
		}
		out.Positions = append(out.Positions, p)
	}
	for _, r := range res.Responses {
		out.Responses = append(out.Responses, append([]byte(nil), r...))
	}
	out.CommandResults = append(out.CommandResults, res.CommandResults...)
	out.Media += len(res.Media)
	out.Close = out.Close || res.Close
	out.AckPolicy = res.AckPolicy
}

func buildRequest(h *HTTPRequest) (*http.Request, error) {
	method := h.Method
	if method == "" {
		method = http.MethodGet
	}
	var body []byte
	if h.BodyHex != "" {
		b, err := hex.DecodeString(h.BodyHex)
		if err != nil {
			return nil, err
		}
		body = b
	} else {
		body = []byte(h.Body)
	}
	req := httptest.NewRequest(method, h.URL, bytes.NewReader(body))
	for k, v := range h.Headers {
		req.Header.Set(k, v)
	}
	if h.Remote != "" {
		req.RemoteAddr = h.Remote
	}
	return req, nil
}

// normalizeJSON converts json.Number values to int64 (when integral) or
// float64, recursively.
func normalizeJSON(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		f, _ := x.Float64()
		return f
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, vv := range x {
			m[k] = normalizeJSON(vv)
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, vv := range x {
			s[i] = normalizeJSON(vv)
		}
		return s
	}
	return v
}
