package gateway

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/framing"
	"trackcore/internal/protocol/registry"
)

// Replay bounds.
const (
	MaxReplayBytes     = 64 << 10
	MaxReplayFrames    = 256
	MaxReplayPositions = 1000
	ReplayTimeout      = 5 * time.Second
)

// ReplayRequest asks for an isolated decode (no persistence, no session
// table, no ACK written anywhere).
type ReplayRequest struct {
	Protocol  string            `json:"protocol"`
	Hex       string            `json:"hex,omitempty"`
	Transport string            `json:"transport,omitempty"` // tcp (default for stream adapters) | udp
	UniqueID  string            `json:"uniqueId,omitempty"`  // presets an identified session
	Model     string            `json:"model,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
	HTTP      *ReplayHTTP       `json:"http,omitempty"`
}

// ReplayHTTP is an HTTP request to replay against an HTTP adapter.
type ReplayHTTP struct {
	Method      string `json:"method,omitempty"`
	URL         string `json:"url"`
	ContentType string `json:"contentType,omitempty"`
	Body        string `json:"body,omitempty"`
}

// ReplayMedia summarizes decoded media (payload omitted).
type ReplayMedia struct {
	ContentType string `json:"contentType"`
	Name        string `json:"name"`
	Size        int    `json:"size"`
}

// ReplayFrame is the decode of one frame.
type ReplayFrame struct {
	Hex            string                   `json:"hex"`
	Error          string                   `json:"error,omitempty"`
	Identify       string                   `json:"identify,omitempty"`
	Positions      []protocol.Position      `json:"positions"`
	CommandResults []protocol.CommandResult `json:"commandResults,omitempty"`
	Media          []ReplayMedia            `json:"media,omitempty"`
	Responses      []string                 `json:"responses,omitempty"`
	AckPolicy      string                   `json:"ackPolicy,omitempty"`
	Close          bool                     `json:"close,omitempty"`
}

// ReplayResult is the isolated decode outcome.
type ReplayResult struct {
	Protocol   string        `json:"protocol"`
	Transport  string        `json:"transport"`
	Frames     []ReplayFrame `json:"frames"`
	Remainder  string        `json:"remainder,omitempty"`
	Error      string        `json:"error,omitempty"`
	HTTPStatus int           `json:"httpStatus,omitempty"`
	HTTPBody   string        `json:"httpBody,omitempty"`
	Truncated  bool          `json:"truncated,omitempty"`
}

// ErrReplayInput reports an invalid replay request.
var ErrReplayInput = errors.New("gateway: invalid replay request")

// Replay decodes input with the protocol adapter in a fresh session. It
// never persists, never touches live sessions and is bounded in input
// size, frames, positions and time.
func Replay(ctx context.Context, reg *registry.Registry, req ReplayRequest, maxFrame int) (ReplayResult, error) {
	m, ok := reg.Manifest(req.Protocol)
	if !ok {
		return ReplayResult{}, fmt.Errorf("%w: unknown protocol %q", ErrReplayInput, req.Protocol)
	}
	type outcome struct {
		res ReplayResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- outcome{ReplayResult{Protocol: req.Protocol, Error: fmt.Sprintf("adapter panic: %v", p)}, nil}
			}
		}()
		r, err := replay(reg, m, req, maxFrame)
		done <- outcome{r, err}
	}()
	tctx, cancel := context.WithTimeout(ctx, ReplayTimeout)
	defer cancel()
	select {
	case o := <-done:
		return o.res, o.err
	case <-tctx.Done():
		return ReplayResult{Protocol: req.Protocol, Error: "replay timed out"}, nil
	}
}

func replaySession(m protocol.Manifest, req ReplayRequest, t protocol.Transport) *protocol.Session {
	s := protocol.NewSession(m.ID, t, &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 1})
	s.UniqueID = req.UniqueID
	s.Model = req.Model
	if len(req.Options) > 0 {
		s.Options = map[string]string{}
		for k, v := range req.Options {
			s.Options[k] = v
		}
	}
	return s
}

func replay(reg *registry.Registry, m protocol.Manifest, req ReplayRequest, maxFrame int) (ReplayResult, error) {
	out := ReplayResult{Protocol: m.ID, Frames: []ReplayFrame{}}
	if req.HTTP != nil {
		ha, ok := reg.HTTPAdapter(m.ID)
		if !ok {
			return out, fmt.Errorf("%w: %s has no HTTP adapter", ErrReplayInput, m.ID)
		}
		out.Transport = string(protocol.HTTP)
		if len(req.HTTP.Body) > MaxReplayBytes || len(req.HTTP.URL) > 8192 {
			return out, fmt.Errorf("%w: http request too large", ErrReplayInput)
		}
		method := strings.ToUpper(req.HTTP.Method)
		if method == "" {
			method = http.MethodGet
		}
		hr, err := http.NewRequest(method, "http://replay.invalid"+ensureSlash(req.HTTP.URL), bytes.NewReader([]byte(req.HTTP.Body)))
		if err != nil {
			return out, fmt.Errorf("%w: %v", ErrReplayInput, err)
		}
		hr.RemoteAddr = "192.0.2.1:1"
		hr.RequestURI = hr.URL.RequestURI()
		if req.HTTP.ContentType != "" {
			hr.Header.Set("Content-Type", req.HTTP.ContentType)
		}
		s := replaySession(m, req, protocol.HTTP)
		res, derr := ha.DecodeHTTP(hr, s)
		rec := httptest.NewRecorder()
		ha.RespondHTTP(rec, res, derr)
		out.HTTPStatus = rec.Code
		body := rec.Body.String()
		if len(body) > 4096 {
			body = body[:4096]
		}
		out.HTTPBody = body
		f := frameOf(nil, res, derr)
		out.Frames = append(out.Frames, f)
		return out, nil
	}
	a, ok := reg.Adapter(m.ID)
	if !ok {
		return out, fmt.Errorf("%w: %s has no stream adapter (candidate or HTTP-only)", ErrReplayInput, m.ID)
	}
	raw := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ':' {
			return -1
		}
		return r
	}, req.Hex)
	if len(raw) == 0 || len(raw) > 2*MaxReplayBytes {
		return out, fmt.Errorf("%w: hex must be 1..%d bytes", ErrReplayInput, MaxReplayBytes)
	}
	data, err := hex.DecodeString(raw)
	if err != nil {
		return out, fmt.Errorf("%w: invalid hex: %v", ErrReplayInput, err)
	}
	t := protocol.Transport(strings.ToLower(req.Transport))
	if t == "" {
		t = protocol.TCP
		if !m.HasTransport(protocol.TCP) && m.HasTransport(protocol.UDP) {
			t = protocol.UDP
		}
	}
	if t != protocol.TCP && t != protocol.UDP || !m.HasTransport(t) {
		return out, fmt.Errorf("%w: transport %q not supported by %s", ErrReplayInput, req.Transport, m.ID)
	}
	out.Transport = string(t)
	s := replaySession(m, req, t)
	positions := 0
	add := func(frame []byte) {
		res, derr := a.Decode(frame, s)
		if res != nil && res.Identify != "" {
			s.UniqueID = res.Identify
		}
		f := frameOf(frame, res, derr)
		positions += len(f.Positions)
		if positions > MaxReplayPositions {
			out.Truncated = true
			f.Positions = f.Positions[:0]
		}
		out.Frames = append(out.Frames, f)
	}
	if t == protocol.UDP {
		add(data)
		return out, nil
	}
	consumed := 0
	for consumed < len(data) {
		if len(out.Frames) >= MaxReplayFrames {
			out.Truncated = true
			break
		}
		n, skip, ferr := framing.Next(a, data[consumed:], s, maxFrame)
		if ferr != nil {
			if !errors.Is(ferr, protocol.ErrNeedMore) {
				out.Error = ferr.Error()
			}
			break
		}
		if skip > 0 {
			consumed += skip
			continue
		}
		add(data[consumed : consumed+n])
		consumed += n
	}
	if consumed < len(data) {
		out.Remainder = hex.EncodeToString(data[consumed:])
	}
	return out, nil
}

func ensureSlash(u string) string {
	if strings.HasPrefix(u, "/") {
		return u
	}
	return "/" + u
}

func frameOf(frame []byte, res *protocol.Result, err error) ReplayFrame {
	f := ReplayFrame{Positions: []protocol.Position{}}
	if frame != nil {
		f.Hex = hex.EncodeToString(frame)
	}
	if err != nil {
		f.Error = err.Error()
	}
	if res == nil {
		return f
	}
	f.Identify = res.Identify
	if res.Positions != nil {
		f.Positions = res.Positions
	}
	f.CommandResults = res.CommandResults
	for _, md := range res.Media {
		f.Media = append(f.Media, ReplayMedia{ContentType: md.ContentType, Name: md.Name, Size: len(md.Data)})
	}
	for _, r := range res.Responses {
		f.Responses = append(f.Responses, hex.EncodeToString(r))
	}
	switch res.AckPolicy {
	case protocol.AckImmediate:
		f.AckPolicy = "immediate"
	case protocol.AckNone:
		f.AckPolicy = "none"
	default:
		f.AckPolicy = "afterCommit"
	}
	f.Close = res.Close
	return f
}
