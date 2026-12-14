package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"unicode/utf8"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

const charsPerToken = 4

type Snapshot struct {
	System       string
	Instructions []Instruction
	Skills       []Skill
	Setup        Setup
	Tools        []provider.ToolDefinition
	Messages     []message.Message

	LastUsage         Usage
	LastUsageMessages int
	SessionUsage      Usage
}

func (a *Agent) Snapshot() Snapshot {
	req := a.request()
	msgs := make([]message.Message, len(req.Messages))
	for i, m := range req.Messages {
		msgs[i] = message.Message{Role: m.Role, Content: slices.Clone(m.Content)}
	}
	return Snapshot{
		System:            req.System,
		Instructions:      slices.Clone(a.Instructions),
		Skills:            slices.Clone(a.Skills),
		Setup:             a.Setup.clone(),
		Tools:             req.Tools,
		Messages:          msgs,
		LastUsage:         a.lastUsage,
		LastUsageMessages: a.lastUsageCover,
		SessionUsage:      a.sessionUsage,
	}
}

type Size struct {
	Items  int
	Chars  int
	Tokens int
}

type Breakdown struct {
	System        Size
	Instructions  Size
	Skills        Size
	Tools         Size
	UserText      Size
	AssistantText Size
	ToolCalls     Size
	ToolResults   Size
	Total         Size
	Reported      int
}

func (s Snapshot) Breakdown() Breakdown {
	var b Breakdown
	sections := []*Size{&b.System, &b.Instructions, &b.Skills, &b.Tools, &b.UserText, &b.AssistantText, &b.ToolCalls, &b.ToolResults}
	const (
		system = iota
		instructions
		skills
		tools
		userText
		assistantText
		toolCalls
		toolResults
	)

	reported := s.LastUsage.InputTokens + s.LastUsage.OutputTokens
	covered := make([]int, len(sections))
	add := func(section, chars int, isReported bool) {
		sections[section].Items++
		sections[section].Chars += chars
		if isReported {
			covered[section] += chars
		}
	}

	listedChars := 0
	for _, f := range s.Instructions {
		chars := utf8.RuneCountInString(f.Content)
		listedChars += chars
		add(instructions, chars, reported > 0)
	}
	for _, sk := range s.Skills {
		chars := utf8.RuneCountInString(sk.Name) + utf8.RuneCountInString(sk.Description)
		listedChars += chars
		add(skills, chars, reported > 0)
	}
	if s.System != "" {
		add(system, max(utf8.RuneCountInString(s.System)-listedChars, 0), reported > 0)
	}
	for _, t := range s.Tools {
		add(tools, utf8.RuneCountInString(t.Name)+utf8.RuneCountInString(t.Description)+utf8.RuneCount(t.InputSchema), reported > 0)
	}
	for i, m := range s.Messages {
		isReported := reported > 0 && i < s.LastUsageMessages
		for _, block := range m.Content {
			switch v := block.(type) {
			case message.TextBlock:
				section := userText
				if m.Role == message.RoleAssistant {
					section = assistantText
				}
				add(section, utf8.RuneCountInString(v.Text), isReported)
			case message.ToolCallBlock:
				add(toolCalls, utf8.RuneCountInString(v.Name)+utf8.RuneCount(v.Input), isReported)
			case message.ToolResultBlock:
				add(toolResults, utf8.RuneCountInString(v.Content), isReported)
			}
		}
	}

	coveredTotal := 0
	for _, c := range covered {
		coveredTotal += c
	}
	allocated, largest := 0, 0
	for i, size := range sections {
		if coveredTotal > 0 {
			size.Tokens = reported * covered[i] / coveredTotal
			allocated += size.Tokens
		}
		if covered[i] > covered[largest] {
			largest = i
		}
		size.Tokens += (size.Chars - covered[i] + charsPerToken - 1) / charsPerToken
	}
	if reported > 0 {
		sections[largest].Tokens += reported - allocated
		b.Reported = reported
	}
	for _, size := range sections {
		b.Total.Items += size.Items
		b.Total.Chars += size.Chars
		b.Total.Tokens += size.Tokens
	}
	return b
}

type exportTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema any    `json:"input_schema"`
}

type exportText struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Signature string `json:"signature,omitempty"`
}

type exportToolCall struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Input     any    `json:"input"`
	Signature string `json:"signature,omitempty"`
}

type exportToolResult struct {
	Type       string `json:"type"`
	ToolCallID string `json:"tool_call_id"`
	Name       string `json:"name"`
	Content    string `json:"content"`
	IsError    bool   `json:"is_error"`
}

type exportMessage struct {
	Role    message.Role `json:"role"`
	Content []any        `json:"content"`
}

type exportUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type exportSnapshot struct {
	System   string          `json:"system"`
	Tools    []exportTool    `json:"tools"`
	Messages []exportMessage `json:"messages"`
	Usage    struct {
		LastRequest exportUsage `json:"last_request"`
		Session     exportUsage `json:"session"`
	} `json:"usage"`
}

func jsonValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	if json.Valid(raw) {
		return raw
	}
	return string(raw)
}

func (s Snapshot) encode() ([]byte, error) {
	out := exportSnapshot{
		System:   s.System,
		Tools:    make([]exportTool, 0, len(s.Tools)),
		Messages: make([]exportMessage, 0, len(s.Messages)),
	}
	out.Usage.LastRequest = exportUsage(s.LastUsage)
	out.Usage.Session = exportUsage(s.SessionUsage)
	for _, t := range s.Tools {
		out.Tools = append(out.Tools, exportTool{Name: t.Name, Description: t.Description, InputSchema: jsonValue(t.InputSchema)})
	}
	for _, m := range s.Messages {
		em := exportMessage{Role: m.Role, Content: make([]any, 0, len(m.Content))}
		for _, block := range m.Content {
			switch v := block.(type) {
			case message.TextBlock:
				em.Content = append(em.Content, exportText{Type: "text", Text: v.Text, Signature: v.Signature})
			case message.ToolCallBlock:
				em.Content = append(em.Content, exportToolCall{Type: "tool_call", ID: v.ID, Name: v.Name, Input: jsonValue(v.Input), Signature: v.Signature})
			case message.ToolResultBlock:
				em.Content = append(em.Content, exportToolResult{Type: "tool_result", ToolCallID: v.ToolCallID, Name: v.Name, Content: v.Content, IsError: v.IsError})
			}
		}
		out.Messages = append(out.Messages, em)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s Snapshot) Save(path string) error {
	data, err := s.encode()
	if err != nil {
		return fmt.Errorf("agent: encode context: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("agent: save context: %w", err)
	}
	return nil
}
