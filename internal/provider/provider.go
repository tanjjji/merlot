// Package provider defines the model-agnostic interface the agent loop uses
// to talk to a language model backend, plus the shared request/response
// types every adapter translates to and from.
package provider

import (
	"context"
	"encoding/json"

	"github.com/tanjjji/merlot/internal/message"
)

// ToolDefinition describes a tool available to the model, in a form every
// adapter can translate into its own wire format (Anthropic's input_schema,
// OpenAI's function.parameters, etc).
type ToolDefinition struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

type CompleteRequest struct {
	System   string
	Messages []message.Message
	Tools    []ToolDefinition
}

type StopReason string

const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
)

type CompleteResponse struct {
	Message    message.Message
	StopReason StopReason
}

type Capabilities struct {
	ContextWindowTokens   int
	SupportsParallelTools bool
}

// Provider is implemented by each model backend adapter. Complete is
// non-streaming by design for this phase: it returns only once the model
// has finished the turn.
type Provider interface {
	Name() string
	Capabilities() Capabilities
	Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
}
