package message

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const (
	blockText       = "text"
	blockToolCall   = "tool_call"
	blockToolResult = "tool_result"
)

type textJSON struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Signature string `json:"signature,omitempty"`
}

type toolCallJSON struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input,omitempty"`
	InputRaw  string          `json:"input_raw,omitempty"`
	Signature string          `json:"signature,omitempty"`
}

type toolResultJSON struct {
	Type       string `json:"type"`
	ToolCallID string `json:"tool_call_id"`
	Name       string `json:"name"`
	Content    string `json:"content"`
	IsError    bool   `json:"is_error"`
}

func (m Message) MarshalJSON() ([]byte, error) {
	out := struct {
		Role    Role  `json:"role"`
		Content []any `json:"content"`
	}{Role: m.Role, Content: make([]any, 0, len(m.Content))}

	for i, block := range m.Content {
		switch v := block.(type) {
		case TextBlock:
			out.Content = append(out.Content, textJSON{Type: blockText, Text: v.Text, Signature: v.Signature})
		case ToolCallBlock:
			call := toolCallJSON{Type: blockToolCall, ID: v.ID, Name: v.Name, Signature: v.Signature}
			if json.Valid(v.Input) {
				call.Input = v.Input
			} else {
				call.InputRaw = string(v.Input)
			}
			out.Content = append(out.Content, call)
		case ToolResultBlock:
			out.Content = append(out.Content, toolResultJSON{Type: blockToolResult, ToolCallID: v.ToolCallID, Name: v.Name, Content: v.Content, IsError: v.IsError})
		default:
			return nil, fmt.Errorf("message: content[%d]: unsupported block %T", i, block)
		}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (m *Message) UnmarshalJSON(data []byte) error {
	var in struct {
		Role    Role              `json:"role"`
		Content []json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if in.Role != RoleUser && in.Role != RoleAssistant {
		return fmt.Errorf("message: unknown role %q", in.Role)
	}

	content := make([]ContentBlock, 0, len(in.Content))
	for i, raw := range in.Content {
		block, err := decodeBlock(raw)
		if err != nil {
			return fmt.Errorf("message: content[%d]: %w", i, err)
		}
		content = append(content, block)
	}
	*m = Message{Role: in.Role, Content: content}
	return nil
}

func decodeBlock(raw json.RawMessage) (ContentBlock, error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, err
	}

	switch head.Type {
	case blockText:
		var b textJSON
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, err
		}
		return TextBlock{Text: b.Text, Signature: b.Signature}, nil
	case blockToolCall:
		var b toolCallJSON
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, err
		}
		input := b.Input
		if string(input) == "null" {
			input = nil
		}
		if b.InputRaw != "" {
			input = json.RawMessage(b.InputRaw)
		}
		return ToolCallBlock{ID: b.ID, Name: b.Name, Input: input, Signature: b.Signature}, nil
	case blockToolResult:
		var b toolResultJSON
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, err
		}
		return ToolResultBlock{ToolCallID: b.ToolCallID, Name: b.Name, Content: b.Content, IsError: b.IsError}, nil
	default:
		return nil, fmt.Errorf("unknown block type %q", head.Type)
	}
}
