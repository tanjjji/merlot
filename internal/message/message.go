package message

import (
	"encoding/json"
	"strings"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type ContentBlock interface {
	isContentBlock()
}

// Signature is an opaque token some providers attach to a block (Gemini's
// thought signatures) and require back, unchanged, on the same block in
// later requests. Providers that don't use it ignore it.

type TextBlock struct {
	Text      string
	Signature string
}

type ToolCallBlock struct {
	ID        string
	Name      string
	Input     json.RawMessage
	Signature string
}

type ToolResultBlock struct {
	ToolCallID string
	Name       string
	Content    string
	IsError    bool
}

func (TextBlock) isContentBlock()       {}
func (ToolCallBlock) isContentBlock()   {}
func (ToolResultBlock) isContentBlock() {}

type Message struct {
	Role    Role
	Content []ContentBlock
}

func (m Message) Text() string {
	var sb strings.Builder
	for _, b := range m.Content {
		if t, ok := b.(TextBlock); ok {
			sb.WriteString(t.Text)
		}
	}
	return sb.String()
}
