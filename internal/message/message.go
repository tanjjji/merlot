// Package message defines the canonical, provider-agnostic representation
// of conversation history used throughout the harness.
package message

import "encoding/json"

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// ContentBlock is one piece of a message's content. A Message may mix
// multiple blocks (e.g. text followed by a tool call).
type ContentBlock interface {
	isContentBlock()
}

type TextBlock struct {
	Text string
}

// ToolCallBlock represents the model asking to invoke a tool.
type ToolCallBlock struct {
	ID    string // provider-assigned id, echoed back in the matching ToolResultBlock
	Name  string
	Input json.RawMessage
}

// ToolResultBlock represents the outcome of executing a ToolCallBlock.
type ToolResultBlock struct {
	ToolCallID string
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

// Text concatenates all TextBlock content in the message, ignoring other
// block types. Convenient for display and for simple prompts.
func (m Message) Text() string {
	var s string
	for _, b := range m.Content {
		if t, ok := b.(TextBlock); ok {
			s += t.Text
		}
	}
	return s
}
