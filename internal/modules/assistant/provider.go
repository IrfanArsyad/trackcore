package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
)

// Provider-neutral types used by the tool-use loop (service.go). Each
// provider (anthropic.go, openai.go) keeps its own native transcript inside a
// chatSession so that provider-specific blocks (thinking signatures, fallback
// markers, tool_call ids) are echoed back exactly as received.

// toolDef is one tool offered to the model.
type toolDef struct {
	Name        string
	Description string
	// Schema is a JSON-Schema object: {"type":"object","properties",...,
	// "required",[...],"additionalProperties":false}.
	Schema map[string]any
}

// toolCall is one tool invocation requested by the model. Input is the raw
// JSON exactly as streamed (it may be invalid or truncated; the executor
// validates it against the tool schema before running anything).
type toolCall struct {
	ID    string
	Name  string
	Input string
}

// toolResult answers one toolCall.
type toolResult struct {
	CallID  string
	Name    string
	Content string
	IsError bool
}

// usage counts tokens of one or more provider calls.
type usage struct {
	Input  int64 `json:"inputTokens"`
	Output int64 `json:"outputTokens"`
}

func (u *usage) add(o usage) { u.Input += o.Input; u.Output += o.Output }

// Normalised stop reasons (also the `done.stopReason` SSE values).
const (
	stopEndTurn   = "end_turn"
	stopToolUse   = "tool_use"
	stopMaxTokens = "max_tokens"
	stopRefusal   = "refusal"
	stopPauseTurn = "pause_turn"
	stopToolLimit = "tool_limit"
	stopCanceled  = "canceled"
	stopError     = "error"
)

// stepResult is the outcome of one model call.
type stepResult struct {
	Calls []toolCall
	Stop  string
	Usage usage
	Model string
}

// historyTurn is one stored message replayed to the model as plain text.
type historyTurn struct {
	Role string // user | assistant
	Text string
}

// chatSession holds the provider-native transcript of one chat request.
type chatSession interface {
	// Step calls the model with the current transcript, streams text deltas
	// to onText and appends the assistant reply to the transcript.
	Step(ctx context.Context, onText func(string)) (stepResult, error)
	// AddToolResults answers every call of the previous step (Anthropic: all
	// tool_result blocks in ONE user message; OpenAI: one tool message each).
	AddToolResults(results []toolResult)
	// FinalStep makes the next Step answer without tools (tool_choice none),
	// used when the tool-round budget is exhausted.
	FinalStep()
}

// provider is one configured model endpoint.
type provider interface {
	Info() providerInfo
	// Configured reports whether the provider can be used (credentials and
	// base URL accepted by the egress policy).
	Configured() bool
	NewSession(system string, tools []toolDef, history []historyTurn, user string) chatSession
}

// providerInfo is the public description returned by GET /assistant/info.
// It never carries keys or base URLs.
type providerInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Model string `json:"model"`
}

// providerError is a classified provider failure. Message is safe to show
// (it never contains provider response bodies, keys or URLs).
type providerError struct {
	Code   string // provider_rate_limited | provider_unavailable | provider_auth | provider_model_not_found | provider_rejected | provider_timeout | canceled
	Status int    // upstream HTTP status, 0 for transport errors
	cause  error
}

func (e *providerError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("assistant provider: %s (status %d): %v", e.Code, e.Status, e.cause)
	}
	return fmt.Sprintf("assistant provider: %s (status %d)", e.Code, e.Status)
}

func (e *providerError) Unwrap() error { return e.cause }

// classifyStatus maps an upstream HTTP status to a provider error code.
func classifyStatus(status int) string {
	switch {
	case status == 401 || status == 403:
		return "provider_auth"
	case status == 404:
		return "provider_model_not_found"
	case status == 429:
		return "provider_rate_limited"
	case status >= 500:
		return "provider_unavailable"
	default:
		return "provider_rejected"
	}
}

// transportError classifies a non-HTTP failure (context, dial, egress).
func transportError(err error) *providerError {
	switch {
	case errors.Is(err, context.Canceled):
		return &providerError{Code: "canceled", cause: err}
	case errors.Is(err, context.DeadlineExceeded):
		return &providerError{Code: "provider_timeout", cause: err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &providerError{Code: "provider_timeout", cause: err}
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return &providerError{Code: "provider_unavailable", cause: err}
	}
	return &providerError{Code: "provider_unavailable", cause: err}
}

// rawOrEmpty returns s, or "{}" when the model sent no input at all.
func rawOrEmpty(s string) string {
	if len(s) == 0 {
		return "{}"
	}
	return s
}

// mustJSON marshals v (used for tool results built by the executor).
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"error":"unencodable result"}`
	}
	return string(b)
}
