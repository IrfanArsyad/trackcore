package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/egress"
)

// OpenAI-compatible Chat Completions provider over plain net/http (no SDK):
// OpenAI (incl. Codex models), OpenRouter, Gemini's OpenAI endpoint,
// Ollama (/v1), vLLM, LM Studio. Function calling with streaming; providers
// that reject streaming requests or stream malformed tool calls are retried
// without streaming (and the provider then stays non-streaming).

type openAIProvider struct {
	cfg      config.AssistantProvider
	endpoint string
	client   *http.Client
	pol      egress.Policy
	ok       bool
	// noStream is set once the endpoint proved unable to stream tool calls.
	noStream atomic.Bool
	// maxCompletion uses max_completion_tokens (api.openai.com) instead of max_tokens.
	maxCompletion bool
}

func newOpenAIProvider(pc config.AssistantProvider, pol egress.Policy, timeout time.Duration) *openAIProvider {
	p := &openAIProvider{cfg: pc}
	pol.Timeout = timeout
	if pol.MaxResponseBytes <= 0 || pol.MaxResponseBytes < 8<<20 {
		pol.MaxResponseBytes = 8 << 20
	}
	p.pol = pol
	p.client = pol.Client()
	base := strings.TrimRight(strings.TrimSpace(pc.BaseURL), "/")
	u, err := pol.ValidateURL(base + "/chat/completions")
	if err != nil || base == "" || pc.Model == "" {
		return p
	}
	p.endpoint = u.String()
	p.maxCompletion = strings.EqualFold(u.Hostname(), "api.openai.com")
	p.ok = true
	return p
}

func (p *openAIProvider) Info() providerInfo {
	return providerInfo{ID: p.cfg.ID, Name: displayName(p.cfg), Type: "openai", Model: p.cfg.Model}
}

func (p *openAIProvider) Configured() bool { return p.ok }

// ---------------------------------------------------------------- wire types

type oaFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type oaToolCall struct {
	ID       string     `json:"id"`
	Type     string     `json:"type"`
	Function oaFunction `json:"function"`
}

type oaMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []oaToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type oaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type oaRequest struct {
	Model               string      `json:"model"`
	Messages            []oaMessage `json:"messages"`
	Tools               []oaTool    `json:"tools,omitempty"`
	ToolChoice          string      `json:"tool_choice,omitempty"`
	Stream              bool        `json:"stream"`
	StreamOptions       *oaStreamOp `json:"stream_options,omitempty"`
	MaxTokens           int         `json:"max_tokens,omitempty"`
	MaxCompletionTokens int         `json:"max_completion_tokens,omitempty"`
	ReasoningEffort     string      `json:"reasoning_effort,omitempty"`
}

type oaStreamOp struct {
	IncludeUsage bool `json:"include_usage"`
}

type oaUsage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
}

// oaArgs accepts arguments as a JSON string (standard) or an object
// (some Ollama versions).
type oaArgs string

func (a *oaArgs) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*a = oaArgs(s)
		return nil
	}
	if string(b) == "null" {
		return nil
	}
	*a = oaArgs(b)
	return nil
}

type oaDeltaCall struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments oaArgs `json:"arguments"`
	} `json:"function"`
}

type oaChunk struct {
	Choices []struct {
		Delta struct {
			Content   *string       `json:"content"`
			ToolCalls []oaDeltaCall `json:"tool_calls"`
		} `json:"delta"`
		Message *struct {
			Content   *string       `json:"content"`
			ToolCalls []oaDeltaCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *oaUsage       `json:"usage"`
	Model string         `json:"model"`
	Error *oaErrorDetail `json:"error"`
}

type oaErrorDetail struct {
	Message string `json:"message"`
}

// ---------------------------------------------------------------- session

type openAISession struct {
	p        *openAIProvider
	messages []oaMessage
	tools    []oaTool
	final    bool
	pending  []toolCall
}

func strp(s string) *string { return &s }

func (p *openAIProvider) NewSession(system string, tools []toolDef, history []historyTurn, user string) chatSession {
	s := &openAISession{p: p}
	s.messages = append(s.messages, oaMessage{Role: "system", Content: strp(system)})
	for _, h := range history {
		s.messages = append(s.messages, oaMessage{Role: h.Role, Content: strp(h.Text)})
	}
	s.messages = append(s.messages, oaMessage{Role: "user", Content: strp(user)})
	for _, t := range tools {
		var ot oaTool
		ot.Type = "function"
		ot.Function.Name, ot.Function.Description, ot.Function.Parameters = t.Name, t.Description, t.Schema
		s.tools = append(s.tools, ot)
	}
	return s
}

func (s *openAISession) request(stream bool) oaRequest {
	r := oaRequest{Model: s.p.cfg.Model, Messages: s.messages, Tools: s.tools, ToolChoice: "auto", Stream: stream,
		ReasoningEffort: strings.ToLower(strings.TrimSpace(s.p.cfg.Effort))}
	if s.final {
		r.ToolChoice = "none"
	}
	if stream {
		r.StreamOptions = &oaStreamOp{IncludeUsage: true}
	}
	if mt := s.p.cfg.MaxTokens; mt > 0 {
		if s.p.maxCompletion {
			r.MaxCompletionTokens = mt
		} else {
			r.MaxTokens = mt
		}
	}
	return r
}

func (s *openAISession) Step(ctx context.Context, onText func(string)) (stepResult, error) {
	emitted := false
	text := func(t string) { emitted = true; onText(t) }
	if !s.p.noStream.Load() {
		res, content, malformed, err := s.call(ctx, true, text)
		var pe *providerError
		retry := malformed || (errors.As(err, &pe) && (pe.Status == 400 || pe.Status == 415 || pe.Status == 422 || pe.Status == 501))
		if !retry {
			if err != nil {
				return stepResult{}, err
			}
			s.commit(content, res.Calls)
			return res, nil
		}
		// The endpoint cannot stream (tool calls): retry the same step without
		// streaming and keep it non-streaming for the rest of its lifetime.
		s.p.noStream.Store(true)
	}
	quiet := func(t string) {
		if !emitted {
			onText(t)
		}
	}
	res, content, _, err := s.call(ctx, false, quiet)
	if err != nil {
		return stepResult{}, err
	}
	s.commit(content, res.Calls)
	return res, nil
}

func (s *openAISession) commit(content string, calls []toolCall) {
	m := oaMessage{Role: "assistant"}
	if content != "" || len(calls) == 0 {
		m.Content = strp(content)
	}
	for _, c := range calls {
		args := c.Input
		if !json.Valid([]byte(args)) {
			args = "{}"
		}
		m.ToolCalls = append(m.ToolCalls, oaToolCall{ID: c.ID, Type: "function", Function: oaFunction{Name: c.Name, Arguments: args}})
	}
	s.messages = append(s.messages, m)
	s.pending = calls
}

func (s *openAISession) AddToolResults(results []toolResult) {
	for _, r := range results {
		s.messages = append(s.messages, oaMessage{Role: "tool", ToolCallID: r.CallID, Content: strp(r.Content)})
	}
	s.pending = nil
}

func (s *openAISession) FinalStep() { s.final = true }

// call performs one Chat Completions request. malformed reports streamed
// tool calls without a name or with invalid JSON arguments.
func (s *openAISession) call(ctx context.Context, stream bool, onText func(string)) (stepResult, string, bool, error) {
	body, err := json.Marshal(s.request(stream))
	if err != nil {
		return stepResult{}, "", false, &providerError{Code: "provider_rejected", cause: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.p.endpoint, bytes.NewReader(body))
	if err != nil {
		return stepResult{}, "", false, &providerError{Code: "provider_rejected", cause: err}
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	if k := s.p.cfg.APIKey.Get(); k != "" {
		req.Header.Set("Authorization", "Bearer "+k)
	}
	resp, err := s.p.pol.Do(s.p.client, req)
	if err != nil {
		return stepResult{}, "", false, transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return stepResult{}, "", false, &providerError{Code: classifyStatus(resp.StatusCode), Status: resp.StatusCode,
			cause: fmt.Errorf("http %d", resp.StatusCode)}
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if stream && strings.Contains(ct, "text/event-stream") {
		return s.readStream(ctx, resp.Body, onText)
	}
	// Non-streaming body (or a server that ignored stream=true).
	b, err := s.p.pol.ReadBody(resp)
	if err != nil {
		return stepResult{}, "", false, transportError(err)
	}
	var c oaChunk
	if err := json.Unmarshal(b, &c); err != nil {
		return stepResult{}, "", false, &providerError{Code: "provider_rejected", cause: errors.New("malformed response")}
	}
	if c.Error != nil {
		return stepResult{}, "", false, &providerError{Code: "provider_rejected", cause: errors.New("provider error")}
	}
	acc := newOAAcc()
	if len(c.Choices) > 0 {
		ch := c.Choices[0]
		msg := ch.Message
		if msg == nil {
			msg = &struct {
				Content   *string       `json:"content"`
				ToolCalls []oaDeltaCall `json:"tool_calls"`
			}{Content: ch.Delta.Content, ToolCalls: ch.Delta.ToolCalls}
		}
		if msg.Content != nil && *msg.Content != "" {
			acc.text.WriteString(*msg.Content)
			onText(*msg.Content)
		}
		acc.addCalls(msg.ToolCalls)
		if ch.FinishReason != nil {
			acc.finish = *ch.FinishReason
		}
	}
	if c.Usage != nil {
		acc.usage = usage{Input: c.Usage.PromptTokens, Output: c.Usage.CompletionTokens}
	}
	acc.model = c.Model
	res, malformed := acc.result()
	return res, acc.text.String(), malformed, nil
}

func (s *openAISession) readStream(ctx context.Context, body io.Reader, onText func(string)) (stepResult, string, bool, error) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	acc := newOAAcc()
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue // event:, id:, comments, blank separators
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var c oaChunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			continue
		}
		if c.Error != nil {
			return stepResult{}, "", false, &providerError{Code: "provider_rejected", cause: errors.New("provider stream error")}
		}
		if c.Model != "" {
			acc.model = c.Model
		}
		if c.Usage != nil {
			acc.usage = usage{Input: c.Usage.PromptTokens, Output: c.Usage.CompletionTokens}
		}
		for _, ch := range c.Choices {
			if ch.Delta.Content != nil && *ch.Delta.Content != "" {
				acc.text.WriteString(*ch.Delta.Content)
				onText(*ch.Delta.Content)
			}
			acc.addCalls(ch.Delta.ToolCalls)
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				acc.finish = *ch.FinishReason
			}
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return stepResult{}, "", false, transportError(ctx.Err())
		}
		return stepResult{}, "", false, transportError(err)
	}
	if ctx.Err() != nil {
		return stepResult{}, "", false, transportError(ctx.Err())
	}
	res, malformed := acc.result()
	return res, acc.text.String(), malformed, nil
}

// oaAcc accumulates streamed tool-call fragments by index.
type oaAcc struct {
	text   strings.Builder
	calls  []*oaPartial
	byIdx  map[int]*oaPartial
	finish string
	usage  usage
	model  string
}

type oaPartial struct {
	id, name string
	args     strings.Builder
}

func newOAAcc() *oaAcc { return &oaAcc{byIdx: map[int]*oaPartial{}} }

func (a *oaAcc) addCalls(cs []oaDeltaCall) {
	for _, d := range cs {
		var p *oaPartial
		switch {
		case d.Index != nil:
			p = a.byIdx[*d.Index]
			if p == nil {
				p = &oaPartial{}
				a.byIdx[*d.Index] = p
				a.calls = append(a.calls, p)
			}
		case d.ID != "" || len(a.calls) == 0 || (d.Function.Name != "" && a.calls[len(a.calls)-1].name != ""):
			// providers without an index send each call complete
			p = &oaPartial{}
			a.calls = append(a.calls, p)
		default:
			p = a.calls[len(a.calls)-1]
		}
		if d.ID != "" {
			p.id = d.ID
		}
		if d.Function.Name != "" {
			p.name += d.Function.Name
		}
		p.args.WriteString(string(d.Function.Arguments))
	}
}

func (a *oaAcc) result() (stepResult, bool) {
	res := stepResult{Usage: a.usage, Model: a.model}
	malformed := false
	for i, p := range a.calls {
		args := strings.TrimSpace(p.args.String())
		if p.name == "" || (args != "" && !json.Valid([]byte(args))) {
			malformed = true
		}
		id := p.id
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		res.Calls = append(res.Calls, toolCall{ID: id, Name: p.name, Input: rawOrEmpty(args)})
	}
	switch a.finish {
	case "length":
		res.Stop = stopMaxTokens
	case "content_filter":
		res.Stop = stopRefusal
	case "tool_calls", "function_call":
		res.Stop = stopToolUse
	default:
		res.Stop = stopEndTurn
	}
	// Ollama and others report "stop" together with tool calls.
	if len(res.Calls) > 0 && res.Stop == stopEndTurn {
		res.Stop = stopToolUse
	}
	return res, malformed
}
