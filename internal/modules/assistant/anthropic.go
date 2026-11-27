package assistant

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"trackcore/internal/core/config"
	"trackcore/internal/core/egress"
)

// Anthropic provider through the official Go SDK (Beta namespace, needed for
// the server-side refusal fallback). Manual agentic loop (service.go owns the
// loop because tools run in-process with the caller's principal and every
// step streams to the browser):
//   - model from config (default claude-opus-5-5); `thinking` is omitted
//     (always on for Opus 5.5; never disabled/budget_tokens);
//     output_config.effort from config (default medium);
//   - streamed; tools carry eager_input_streaming and their parsed input is
//     validated against the schema before running (tools.go);
//   - tool_choice auto (forced any/tool is a 400 on Opus 5.5); no prefill;
//   - fallbacks "default" with beta server-side-fallback-2026-07-01;
//   - cache_control breakpoint on the stable system prompt (tools render
//     before it, so tools+system are cached together) plus top-level
//     automatic caching for the growing tool loop;
//   - stop reasons refusal / max_tokens / pause_turn / tool_use handled by
//     the loop; typed *anthropic.Error mapped most-specific-first.

const (
	defaultAnthropicModel = "claude-opus-5-5"
	defaultMaxTokens      = 16000
	defaultEffort         = "medium"
)

type anthropicProvider struct {
	cfg       config.AssistantProvider
	client    anthropic.Client
	model     string
	maxTokens int64
	effort    anthropic.BetaOutputConfigEffort
	eager     bool
	ok        bool
}

func newAnthropicProvider(pc config.AssistantProvider, pol egress.Policy, timeout time.Duration, maxRetries int) *anthropicProvider {
	p := &anthropicProvider{cfg: pc, model: pc.Model, maxTokens: int64(pc.MaxTokens), effort: anthropic.BetaOutputConfigEffort(strings.ToLower(pc.Effort))}
	if p.model == "" {
		p.model = defaultAnthropicModel
	}
	if p.maxTokens <= 0 {
		p.maxTokens = defaultMaxTokens
	}
	switch p.effort {
	case anthropic.BetaOutputConfigEffortLow, anthropic.BetaOutputConfigEffortMedium, anthropic.BetaOutputConfigEffortHigh,
		anthropic.BetaOutputConfigEffortXhigh, anthropic.BetaOutputConfigEffortMax:
	default:
		p.effort = defaultEffort
	}
	pol.Timeout = timeout
	opts := []option.RequestOption{
		// Credentials and base URL come only from TrackCore configuration,
		// never from ambient ANTHROPIC_* variables or profile files.
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(pc.APIKey.Get()),
		option.WithHTTPClient(pol.Client()),
		option.WithMaxRetries(maxRetries),
		option.WithRequestTimeout(timeout),
		option.WithoutOpenTelemetry(),
	}
	base := strings.TrimSpace(pc.BaseURL)
	// Eager input streaming is sent to the Anthropic API itself; a custom
	// base URL may be a proxy that rejects the field.
	p.eager = base == ""
	if base != "" {
		if _, err := pol.ValidateURL(base); err != nil {
			return p // ok=false: base URL blocked by the egress policy
		}
		if u, err := url.Parse(base); err == nil && strings.HasSuffix(strings.ToLower(u.Hostname()), "anthropic.com") {
			p.eager = true
		}
		opts = append(opts, option.WithBaseURL(base))
	}
	p.client = anthropic.NewClient(opts...)
	p.ok = pc.APIKey.Get() != ""
	return p
}

func (p *anthropicProvider) Info() providerInfo {
	return providerInfo{ID: p.cfg.ID, Name: displayName(p.cfg), Type: "anthropic", Model: p.model}
}

func (p *anthropicProvider) Configured() bool { return p.ok }

func (p *anthropicProvider) NewSession(system string, tools []toolDef, history []historyTurn, user string) chatSession {
	s := &anthropicSession{p: p, system: system}
	for _, t := range tools {
		props, _ := t.Schema["properties"].(map[string]any)
		req, _ := t.Schema["required"].([]string)
		tp := anthropic.BetaToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{Properties: props, Required: req,
				ExtraFields: map[string]any{"additionalProperties": false}},
		}
		if p.eager {
			tp.EagerInputStreaming = anthropic.Bool(true)
		}
		s.tools = append(s.tools, anthropic.BetaToolUnionParam{OfTool: &tp})
	}
	for _, h := range history {
		if h.Role == "assistant" {
			s.messages = append(s.messages, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{
				Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(h.Text)}}})
		} else {
			s.messages = append(s.messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(h.Text)))
		}
	}
	s.messages = append(s.messages, anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(user)))
	return s
}

type anthropicSession struct {
	p        *anthropicProvider
	system   string
	tools    []anthropic.BetaToolUnionParam
	messages []anthropic.BetaMessageParam
	pending  []toolCall
	final    bool
}

func (s *anthropicSession) params() anthropic.BetaMessageNewParams {
	choice := anthropic.BetaToolChoiceUnionParam{OfAuto: &anthropic.BetaToolChoiceAutoParam{}}
	if s.final {
		choice = anthropic.BetaToolChoiceUnionParam{OfNone: &anthropic.BetaToolChoiceNoneParam{}}
	}
	return anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(s.p.model),
		MaxTokens: s.p.maxTokens,
		System: []anthropic.BetaTextBlockParam{{
			Text:         s.system,
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		}},
		Messages:     s.messages,
		Tools:        s.tools,
		ToolChoice:   choice,
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: s.p.effort},
		CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		Fallbacks:    anthropic.BetaFallbacksParamOfDefault(),
		Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	}
}

func (s *anthropicSession) Step(ctx context.Context, onText func(string)) (stepResult, error) {
	stream := s.p.client.Beta.Messages.NewStreaming(ctx, s.params())
	defer stream.Close()
	msg := anthropic.BetaMessage{}
	partial := map[int64]*strings.Builder{}
	for stream.Next() {
		ev := stream.Current()
		if err := msg.Accumulate(ev); err != nil {
			return stepResult{}, &providerError{Code: "provider_rejected", cause: err}
		}
		if ev.Type == "content_block_delta" {
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					onText(ev.Delta.Text)
				}
			case "input_json_delta":
				b := partial[ev.Index]
				if b == nil {
					b = &strings.Builder{}
					partial[ev.Index] = b
				}
				b.WriteString(ev.Delta.PartialJSON)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return stepResult{}, anthropicError(err)
	}
	res := stepResult{Stop: normStop(string(msg.StopReason)), Model: string(msg.Model),
		Usage: usage{Input: msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens,
			Output: msg.Usage.OutputTokens}}
	// After a mid-output refusal fallback, blocks of the declined attempt
	// before the last `fallback` block (thinking, tool_use) are neither
	// echoed back nor executed; the fallback block itself stays in place.
	lastFallback := -1
	for i, c := range msg.Content {
		if c.Type == "fallback" {
			lastFallback = i
		}
	}
	blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(msg.Content))
	for i, c := range msg.Content {
		if i < lastFallback {
			switch c.Type {
			case "thinking", "redacted_thinking", "tool_use", "server_tool_use":
				continue
			}
		}
		blocks = append(blocks, c.ToParam())
		if c.Type == "tool_use" {
			raw := ""
			if b := partial[int64(i)]; b != nil {
				raw = b.String()
			}
			if raw == "" {
				raw = string(c.Input)
			}
			res.Calls = append(res.Calls, toolCall{ID: c.ID, Name: c.Name, Input: rawOrEmpty(raw)})
		}
	}
	if len(blocks) > 0 {
		am := msg.ToParam()
		am.OfAssistant.Content = blocks
		s.messages = append(s.messages, am)
	}
	s.pending = res.Calls
	return res, nil
}

func (s *anthropicSession) AddToolResults(results []toolResult) {
	blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(results))
	for _, r := range results {
		blocks = append(blocks, anthropic.NewBetaToolResultBlock(r.CallID, r.Content, r.IsError))
	}
	if len(blocks) > 0 {
		// Every tool_result of the turn goes into ONE user message.
		s.messages = append(s.messages, anthropic.NewBetaUserMessage(blocks...))
	}
	s.pending = nil
}

func (s *anthropicSession) FinalStep() { s.final = true }

func normStop(r string) string {
	switch r {
	case "end_turn", "stop_sequence":
		return stopEndTurn
	case "tool_use":
		return stopToolUse
	case "max_tokens", "model_context_window_exceeded":
		return stopMaxTokens
	case "refusal":
		return stopRefusal
	case "pause_turn":
		return stopPauseTurn
	case "":
		return stopEndTurn
	}
	return r
}

// anthropicError maps SDK errors most-specific-first: typed API errors by
// status (404 model, 429 rate limit, 5xx/529 overload, 401/403 auth, other
// 4xx), then transport errors (cancellation, timeout, connection).
func anthropicError(err error) *providerError {
	var apierr *anthropic.Error
	if errors.As(err, &apierr) {
		switch {
		case apierr.StatusCode == 404:
			return &providerError{Code: "provider_model_not_found", Status: 404, cause: errors.New("not found")}
		case apierr.StatusCode == 429:
			return &providerError{Code: "provider_rate_limited", Status: 429, cause: errors.New("rate limited")}
		case apierr.StatusCode >= 500:
			return &providerError{Code: "provider_unavailable", Status: apierr.StatusCode, cause: errors.New("upstream error")}
		default:
			// The SDK error text can echo request details; keep only the status.
			return &providerError{Code: classifyStatus(apierr.StatusCode), Status: apierr.StatusCode, cause: errors.New("request rejected")}
		}
	}
	return transportError(err)
}

func displayName(pc config.AssistantProvider) string {
	if pc.Name != "" {
		return pc.Name
	}
	return pc.ID
}
