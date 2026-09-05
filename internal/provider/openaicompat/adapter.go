// Package openaicompat adapts any OpenAI chat/completions-compatible
// endpoint (Ollama, vLLM, LM Studio, ...) to the harness's provider.Provider
// interface.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

// Adapter implements provider.Provider against an OpenAI-compatible
// chat/completions endpoint.
type Adapter struct {
	BaseURL    string // e.g. "http://localhost:11434/v1" for Ollama
	APIKey     string // optional; sent as a Bearer token when set
	Model      string
	HTTPClient *http.Client
}

func New(baseURL, model string) *Adapter {
	return &Adapter{BaseURL: baseURL, Model: model}
}

func (a *Adapter) Name() string { return "openaicompat:" + a.Model }

func (a *Adapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{ContextWindowTokens: 32_000, SupportsParallelTools: false}
}

func (a *Adapter) httpClient() *http.Client {
	if a.HTTPClient != nil {
		return a.HTTPClient
	}
	return http.DefaultClient
}

// --- wire format ---

type wireFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type wireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function wireFunctionCall `json:"function"`
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireFunctionDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type wireTool struct {
	Type     string          `json:"type"`
	Function wireFunctionDef `json:"function"`
}

type wireRequest struct {
	Model    string        `json:"model"`
	Messages []wireMessage `json:"messages"`
	Tools    []wireTool    `json:"tools,omitempty"`
}

type wireChoice struct {
	Message      wireMessage `json:"message"`
	FinishReason string      `json:"finish_reason"`
}

type wireResponse struct {
	Choices []wireChoice `json:"choices"`
	Error   *wireError   `json:"error,omitempty"`
}

type wireError struct {
	Message string `json:"message"`
}

func toWireMessages(system string, msgs []message.Message) []wireMessage {
	var out []wireMessage
	if system != "" {
		out = append(out, wireMessage{Role: "system", Content: system})
	}
	for _, m := range msgs {
		// A canonical message is either a plain user/assistant turn (text
		// and/or tool calls) or a bundle of tool results; it never mixes
		// the two, matching how internal/agent constructs history.
		var toolResults []message.ToolResultBlock
		wm := wireMessage{Role: string(m.Role)}
		for _, b := range m.Content {
			switch v := b.(type) {
			case message.TextBlock:
				wm.Content += v.Text
			case message.ToolCallBlock:
				wm.ToolCalls = append(wm.ToolCalls, wireToolCall{
					ID:   v.ID,
					Type: "function",
					Function: wireFunctionCall{
						Name:      v.Name,
						Arguments: string(v.Input),
					},
				})
			case message.ToolResultBlock:
				toolResults = append(toolResults, v)
			}
		}
		if len(toolResults) > 0 {
			for _, tr := range toolResults {
				out = append(out, wireMessage{
					Role:       "tool",
					Content:    tr.Content,
					ToolCallID: tr.ToolCallID,
				})
			}
			continue
		}
		out = append(out, wm)
	}
	return out
}

func fromWireMessage(wm wireMessage) message.Message {
	m := message.Message{Role: message.RoleAssistant}
	if wm.Content != "" {
		m.Content = append(m.Content, message.TextBlock{Text: wm.Content})
	}
	for _, tc := range wm.ToolCalls {
		input := json.RawMessage(tc.Function.Arguments)
		if len(input) == 0 {
			input = json.RawMessage("{}")
		}
		m.Content = append(m.Content, message.ToolCallBlock{ID: tc.ID, Name: tc.Function.Name, Input: input})
	}
	return m
}

func toStopReason(s string) provider.StopReason {
	switch s {
	case "tool_calls":
		return provider.StopToolUse
	case "length":
		return provider.StopMaxTokens
	default:
		return provider.StopEndTurn
	}
}

func (a *Adapter) Complete(ctx context.Context, req provider.CompleteRequest) (provider.CompleteResponse, error) {
	wreq := wireRequest{
		Model:    a.Model,
		Messages: toWireMessages(req.System, req.Messages),
	}
	for _, t := range req.Tools {
		wreq.Tools = append(wreq.Tools, wireTool{
			Type: "function",
			Function: wireFunctionDef{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.InputSchema,
			},
		})
	}

	body, err := json.Marshal(wreq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+a.APIKey)
	}

	resp, err := a.httpClient().Do(httpReq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: do request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: read response: %w", err)
	}

	var wresp wireResponse
	if err := json.Unmarshal(respBody, &wresp); err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: unmarshal response (status %d): %w", resp.StatusCode, err)
	}

	if resp.StatusCode != http.StatusOK {
		if wresp.Error != nil {
			return provider.CompleteResponse{}, fmt.Errorf("openaicompat: api error: %s", wresp.Error.Message)
		}
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: unexpected status %d: %s", resp.StatusCode, string(respBody))
	}

	if len(wresp.Choices) == 0 {
		return provider.CompleteResponse{}, fmt.Errorf("openaicompat: response had no choices")
	}

	choice := wresp.Choices[0]
	return provider.CompleteResponse{
		Message:    fromWireMessage(choice.Message),
		StopReason: toStopReason(choice.FinishReason),
	}, nil
}

var _ provider.Provider = (*Adapter)(nil)
