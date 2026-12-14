package google

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

// Adapter talks to the Gemini API's native generateContent endpoint.
// BaseURL includes the API version, e.g.
// https://generativelanguage.googleapis.com/v1beta.
type Adapter struct {
	BaseURL string
	APIKey  string
	Model   string
}

type wireFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type wireFunctionResponse struct {
	ID       string            `json:"id,omitempty"`
	Name     string            `json:"name"`
	Response map[string]string `json:"response"`
}

type wirePart struct {
	Text             string                `json:"text,omitempty"`
	Thought          bool                  `json:"thought,omitempty"`
	ThoughtSignature string                `json:"thoughtSignature,omitempty"`
	FunctionCall     *wireFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *wireFunctionResponse `json:"functionResponse,omitempty"`
}

type wireContent struct {
	Role  string     `json:"role,omitempty"`
	Parts []wirePart `json:"parts"`
}

type wireFunctionDeclaration struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	ParametersJSONSchema json.RawMessage `json:"parametersJsonSchema,omitempty"`
}

type wireTool struct {
	FunctionDeclarations []wireFunctionDeclaration `json:"functionDeclarations"`
}

type wireRequest struct {
	SystemInstruction *wireContent  `json:"systemInstruction,omitempty"`
	Contents          []wireContent `json:"contents"`
	Tools             []wireTool    `json:"tools,omitempty"`
}

type wireCandidate struct {
	Content       wireContent `json:"content"`
	FinishReason  string      `json:"finishReason"`
	FinishMessage string      `json:"finishMessage,omitempty"`
}

type wirePromptFeedback struct {
	BlockReason string `json:"blockReason"`
}

type wireUsageMetadata struct {
	PromptTokenCount        int `json:"promptTokenCount"`
	ToolUsePromptTokenCount int `json:"toolUsePromptTokenCount"`
	CandidatesTokenCount    int `json:"candidatesTokenCount"`
	ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
}

func (u wireUsageMetadata) normalize() provider.Usage {
	return provider.Usage{
		InputTokens:  u.PromptTokenCount + u.ToolUsePromptTokenCount,
		OutputTokens: u.CandidatesTokenCount + u.ThoughtsTokenCount,
	}
}

type wireResponse struct {
	Candidates     []wireCandidate     `json:"candidates"`
	PromptFeedback *wirePromptFeedback `json:"promptFeedback,omitempty"`
	UsageMetadata  wireUsageMetadata   `json:"usageMetadata"`
	Error          *wireError          `json:"error,omitempty"`
}

type wireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

func toWireRole(r message.Role) string {
	if r == message.RoleAssistant {
		return "model"
	}
	return "user"
}

// toWireContents carries thought signatures back on the exact part they
// arrived on, which Gemini 3+ enforces for function calls (400 otherwise).
func toWireContents(msgs []message.Message) []wireContent {
	out := make([]wireContent, 0, len(msgs))
	for _, m := range msgs {
		wc := wireContent{Role: toWireRole(m.Role)}
		for _, b := range m.Content {
			switch v := b.(type) {
			case message.TextBlock:
				if v.Text == "" {
					continue
				}
				wc.Parts = append(wc.Parts, wirePart{Text: v.Text, ThoughtSignature: v.Signature})
			case message.ToolCallBlock:
				wc.Parts = append(wc.Parts, wirePart{
					FunctionCall:     &wireFunctionCall{ID: v.ID, Name: v.Name, Args: v.Input},
					ThoughtSignature: v.Signature,
				})
			case message.ToolResultBlock:
				key := "output"
				if v.IsError {
					key = "error"
				}
				wc.Parts = append(wc.Parts, wirePart{FunctionResponse: &wireFunctionResponse{
					ID:       v.ToolCallID,
					Name:     v.Name,
					Response: map[string]string{key: v.Content},
				}})
			}
		}
		// Gemini rejects a content with no parts.
		if len(wc.Parts) == 0 {
			continue
		}
		out = append(out, wc)
	}
	return out
}

func fromWireContent(c wireContent) message.Message {
	m := message.Message{Role: message.RoleAssistant}
	for _, p := range c.Parts {
		switch {
		case p.Thought:
			// Thought summaries only appear when explicitly requested; they are not part of the answer.
		case p.FunctionCall != nil:
			input := p.FunctionCall.Args
			if len(input) == 0 || string(input) == "null" {
				input = json.RawMessage("{}")
			}
			m.Content = append(m.Content, message.ToolCallBlock{
				ID:        p.FunctionCall.ID,
				Name:      p.FunctionCall.Name,
				Input:     input,
				Signature: p.ThoughtSignature,
			})
		case p.Text != "":
			m.Content = append(m.Content, message.TextBlock{Text: p.Text, Signature: p.ThoughtSignature})
		}
	}
	return m
}

func hasToolCall(m message.Message) bool {
	for _, b := range m.Content {
		if _, ok := b.(message.ToolCallBlock); ok {
			return true
		}
	}
	return false
}

// Gemini reports finishReason STOP even when the model calls a function, so
// tool use is detected from the content itself.
func toStopReason(c wireCandidate, m message.Message) (provider.StopReason, error) {
	if hasToolCall(m) {
		return provider.StopToolUse, nil
	}
	switch c.FinishReason {
	case "MAX_TOKENS":
		return provider.StopMaxTokens, nil
	case "STOP", "":
		return provider.StopEndTurn, nil
	}
	// Any other reason (SAFETY, MALFORMED_FUNCTION_CALL, MISSING_THOUGHT_SIGNATURE, ...)
	// with nothing usable would otherwise end the turn silently.
	if len(m.Content) == 0 {
		if c.FinishMessage != "" {
			return "", fmt.Errorf("google: generation stopped (%s): %s", c.FinishReason, c.FinishMessage)
		}
		return "", fmt.Errorf("google: generation stopped (%s)", c.FinishReason)
	}
	return provider.StopEndTurn, nil
}

func (a *Adapter) Complete(ctx context.Context, req provider.CompleteRequest) (provider.CompleteResponse, error) {
	wreq := wireRequest{Contents: toWireContents(req.Messages)}
	if req.System != "" {
		wreq.SystemInstruction = &wireContent{Parts: []wirePart{{Text: req.System}}}
	}
	if len(req.Tools) > 0 {
		decls := make([]wireFunctionDeclaration, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, wireFunctionDeclaration{
				Name:                 t.Name,
				Description:          t.Description,
				ParametersJSONSchema: t.InputSchema,
			})
		}
		wreq.Tools = []wireTool{{FunctionDeclarations: decls}}
	}

	body, err := json.Marshal(wreq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("google: marshal request: %w", err)
	}

	model := strings.TrimPrefix(a.Model, "models/")
	url := a.BaseURL + "/models/" + model + ":generateContent"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("google: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if a.APIKey != "" {
		httpReq.Header.Set("x-goog-api-key", a.APIKey)
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("google: do request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("google: read response: %w", err)
	}

	var wresp wireResponse
	if err := json.Unmarshal(respBody, &wresp); err != nil {
		return provider.CompleteResponse{}, fmt.Errorf("google: unmarshal response (status %d): %w", resp.StatusCode, err)
	}

	if resp.StatusCode != http.StatusOK {
		if wresp.Error != nil {
			return provider.CompleteResponse{}, fmt.Errorf("google: api error (%s): %s", wresp.Error.Status, wresp.Error.Message)
		}
		return provider.CompleteResponse{}, fmt.Errorf("google: unexpected status %d: %s", resp.StatusCode, string(respBody))
	}

	if len(wresp.Candidates) == 0 {
		if wresp.PromptFeedback != nil && wresp.PromptFeedback.BlockReason != "" {
			return provider.CompleteResponse{}, fmt.Errorf("google: prompt blocked (%s)", wresp.PromptFeedback.BlockReason)
		}
		return provider.CompleteResponse{}, fmt.Errorf("google: response had no candidates")
	}

	candidate := wresp.Candidates[0]
	msg := fromWireContent(candidate.Content)
	stop, err := toStopReason(candidate, msg)
	if err != nil {
		return provider.CompleteResponse{}, err
	}
	return provider.CompleteResponse{Message: msg, StopReason: stop, Usage: wresp.UsageMetadata.normalize()}, nil
}

var _ provider.Provider = (*Adapter)(nil)
