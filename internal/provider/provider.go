package provider

import (
	"context"
	"encoding/json"

	"github.com/tanjjji/merlot/internal/message"
)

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

type Provider interface {
	Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
}
