// Package anthropic adapts the Anthropic Messages API to the harness's
// provider.Provider interface.
package anthropic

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

const defaultBaseURL = "https://api.anthropic.com"
const apiVersion = "2023-06-01"
const defaultMaxTokens = 4096

// Adapter implements provider.Provider against the Anthropic Messages API.
type Adapter struct {
	APIKey     string
	Model      string
	BaseURL    string // defaults to defaultBaseURL when empty
	MaxTokens  int    // defaults to defaultMaxTokens when zero
	HTTPClient *http.Client
}

func New(apiKey, model string) *Adapter {
	return &Adapter{APIKey: apiKey, Model: model}
}

func (a *Adapter) Name() string { return "anthropic:" + a.Model }

func (a *Adapter) Capabilities() provider.Capabilities {
	return provider.Capabilities{ContextWindowTokens: 200_000, SupportsParallelTools: true}
}

func (a *Adapter) baseURL() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return defaultBaseURL
}

func (a *Adapter) maxTokens() int {
	if a.MaxTokens != 0 {
		return a.MaxTokens
	}
	return defaultMaxTokens
}

func (a *Adapter) httpClient() *http.Client {
	if a.HTTPClient != nil {
		return a.HTTPClient
	}
	return http.DefaultClient
}

// --- wire format ---

type wireContentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

type wireMessage struct {
	Role    string             `json:"role"`
	Content []wireContentBlock `json:"content"`
}

type wireTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type wireRequest struct {
	Model     string        `json:"model"`
	MaxTokens int           `json:"max_tokens"`
	System    string        `json:"system,omitempty"`
	Messages  []wireMessage `json:"messages"`
	Tools     []wireTool    `json:"tools,omitempty"`
}

type wireResponse struct {
	Content    []wireContentBlock `json:"content"`
	StopReason string             `json:"stop_reason"`
	Error      *wireError         `json:"error,omitempty"`
}

type wireError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func toWireMessages(msgs []message.Message) []wireMessage {
	out := make([]wireMessage, 0, len(msgs))
	for _, m := range msgs {
		wm := wireMessage{Role: string(m.Role)}
		for _, b := range m.Content {
			switch v := b.(type) {
			case message.TextBlock:
				wm.Content = append(wm.Content, wireContentBlock{Type: "text", Text: v.Text})
			case message.ToolCallBlock:
				wm.Content = append(wm.Content, wireContentBlock{Type: "tool_use", ID: v.ID, Name: v.Name, Input: v.Input})
			case message.ToolResultBlock:
				wm.Content = append(wm.Content, wireContentBlock{Type: "tool_result", ToolUseID: v.ToolCallID, Content: v.Content, IsError: v.IsError})
			}
		}
		out = append(out, wm)
	}
	return out
}

func fromWireMessage(content []wireContentBlock) message.Message {
	m := message.Message{Role: message.RoleAssistant}
	for _, b := range content {
		switch b.Type {
		case "text":
			m.Content = append(m.Content, message.TextBlock{Text: b.Text})
		case "tool_use":
			input := b.Input
			if input == nil {
				input = json.RawMessage("{}")
			}
			m.Content = append(m.Content, message.ToolCallBlock{ID: b.ID, Name: b.Name, Input: input})
		}
	}
	return m
}

func toStopReason(s string) provider.StopReason {
	switch s {
	case "tool_use":
		return provider.StopToolUse
	case "max_tokens":
		return provider.StopMaxTokens
	default:
		return provider.StopEndTurn
	}
}

func (a *Adapter) Complete(ctx context.Context, req provider.CompleteRequest) (provider.CompleteResponse, error) {
	wreq := wireRequest{
		Model:     a.Model,
		MaxTokens: a.maxTokens(),
		System:    req.System,
		Messages:  toWireMessages(req.Messages),
	}
	for _, t := range req.Tools {
		wreq.Tools = append(wreq.Tools, wireTool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}

	body, err := json.Marshal(wreq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL()+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", apiVersion)

	resp, err := a.httpClient().Do(httpReq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: do request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: read response: %w", err)
	}

	var wresp wireResponse
	if err := json.Unmarshal(respBody, &wresp); err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: unmarshal response (status %d): %w", resp.StatusCode, err)
	}

	if resp.StatusCode != http.StatusOK {
		if wresp.Error != nil {
			return provider.CompleteResponse{}, fmt.Errorf("anthropic: api error (%s): %s", wresp.Error.Type, wresp.Error.Message)
		}
		return provider.CompleteResponse{}, fmt.Errorf("anthropic: unexpected status %d: %s", resp.StatusCode, string(respBody))
	}

	return provider.CompleteResponse{
		Message:    fromWireMessage(wresp.Content),
		StopReason: toStopReason(wresp.StopReason),
	}, nil
}

var _ provider.Provider = (*Adapter)(nil)
