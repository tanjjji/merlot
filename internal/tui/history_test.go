package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/tool"
)

func TestShowHistory_RedrawsTheRestoredConversation(t *testing.T) {
	m := newTestModel(t)
	before := len(m.log)
	call := func(id string) message.ToolCallBlock {
		return message.ToolCallBlock{ID: id, Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`)}
	}
	m.agent.Restore(agent.Restored{
		Messages: []message.Message{
			{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "list the files"}}},
			{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: "on it"}, call("c1"), call("c2"), call("c3")}},
			{Role: message.RoleUser, Content: []message.ContentBlock{
				message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "a.go"},
				message.ToolResultBlock{ToolCallID: "c2", Name: "Bash", Content: agent.DeniedResult, IsError: true},
				message.ToolResultBlock{ToolCallID: "c3", Name: "Bash", Content: "exit status 1", IsError: true},
			}},
			{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: "done"}}},
		},
		SessionUsage: agent.Usage{InputTokens: 1200, OutputTokens: 80},
	})

	m.ShowHistory()

	type want struct {
		kind   entryKind
		text   string
		status toolStatus
		result string
	}
	wants := []want{
		{kind: entryUser, text: "list the files"},
		{kind: entryAssistant, text: "on it"},
		{kind: entryTool, status: toolDone, result: "a.go"},
		{kind: entryTool, status: toolDenied, result: agent.DeniedResult},
		{kind: entryTool, status: toolFailed, result: "exit status 1"},
		{kind: entryAssistant, text: "done"},
	}
	got := m.log[before:]
	if len(got) != len(wants) {
		t.Fatalf("got %d entries, want %d", len(got), len(wants))
	}
	for i, w := range wants {
		e := got[i]
		if e.kind != w.kind || e.text != w.text {
			t.Errorf("entry %d = kind %v text %q, want kind %v text %q", i, e.kind, e.text, w.kind, w.text)
		}
		if w.kind == entryTool && (!e.finished || e.status != w.status || e.result != w.result || e.toolName != "Bash" || string(e.toolInput) != `{"command":"ls"}`) {
			t.Errorf("tool entry %d = %+v, want status %v and result %q", i, e, w.status, w.result)
		}
	}
	if m.usage != (agent.Usage{InputTokens: 1200, OutputTokens: 80}) {
		t.Errorf("usage = %+v, want the restored session usage", m.usage)
	}
	if m.session.messages != 4 {
		t.Errorf("header counts %d messages, want 4", m.session.messages)
	}
}

func longConversation() []message.Message {
	var msgs []message.Message
	for i := range 30 {
		msgs = append(msgs,
			message.Message{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: fmt.Sprintf("question %d", i)}}},
			message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: fmt.Sprintf("answer %d", i)}}},
		)
	}
	return msgs
}

func TestShowHistory_OpensAtTheEndOfTheConversation(t *testing.T) {
	m := NewModel(agent.New(nil, tool.NewRegistry()), nil)
	m.agent.Restore(agent.Restored{Messages: longConversation()})
	m.ShowHistory()
	m.Notify("resumed session x · 60 messages")

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(*Model)

	if !m.viewport.AtBottom() || m.viewport.YOffset == 0 {
		t.Errorf("offset %d, at bottom %v; want the view at the end", m.viewport.YOffset, m.viewport.AtBottom())
	}
	if !strings.Contains(m.viewport.View(), "resumed session x") {
		t.Errorf("expected the resume notice on screen:\n%s", m.viewport.View())
	}
}

func TestNewSession_OpensAtTheTop(t *testing.T) {
	m := NewModel(agent.New(nil, tool.NewRegistry()), nil)
	for i := range 40 {
		m.Notify(fmt.Sprintf("notice %d", i))
	}

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(*Model)

	if m.viewport.YOffset != 0 {
		t.Errorf("offset = %d, want a new session to open at the top", m.viewport.YOffset)
	}
}
