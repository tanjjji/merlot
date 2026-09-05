package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/tool"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()
	a := agent.New(nil, tool.NewRegistry(), permission.NewRuleGate(permission.DefaultRules))
	m := NewModel(a)
	// Give the viewport a size so appendLog's render path is exercised.
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return updated.(*Model)
}

func TestUpdate_PermissionRequestShowsPromptAndBlocksInput(t *testing.T) {
	m := newTestModel(t)
	respond := make(chan bool, 1)

	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: "run: ls", respond: respond})
	m = updated.(*Model)

	if m.pendingAsk == nil {
		t.Fatal("expected pendingAsk to be set")
	}
	if m.acceptingInput() {
		t.Error("expected input to be blocked while a permission prompt is pending")
	}
}

func TestUpdate_ApprovingPermissionSendsTrueAndClearsPrompt(t *testing.T) {
	m := newTestModel(t)
	respond := make(chan bool, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: "run: ls", respond: respond})
	m = updated.(*Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = updated.(*Model)

	if m.pendingAsk != nil {
		t.Error("expected pendingAsk to be cleared after approval")
	}
	select {
	case v := <-respond:
		if !v {
			t.Error("expected true to be sent on approval")
		}
	default:
		t.Fatal("expected a value on the respond channel")
	}
}

func TestUpdate_DenyingPermissionSendsFalse(t *testing.T) {
	m := newTestModel(t)
	respond := make(chan bool, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Edit", description: "edit foo.go", respond: respond})
	m = updated.(*Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m = updated.(*Model)

	if m.pendingAsk != nil {
		t.Error("expected pendingAsk to be cleared after denial")
	}
	select {
	case v := <-respond:
		if v {
			t.Error("expected false to be sent on denial")
		}
	default:
		t.Fatal("expected a value on the respond channel")
	}
}

func TestUpdate_EnterIsIgnoredWhileProcessing(t *testing.T) {
	m := newTestModel(t)
	m.processing = true
	m.textInput.SetValue("hello")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(*Model)

	if cmd != nil {
		t.Error("expected no command to be dispatched while processing")
	}
	if m.textInput.Value() != "hello" {
		t.Error("expected input to be left untouched while processing")
	}
}

func TestUpdate_ToolCallAndResultAppendLogEntries(t *testing.T) {
	m := newTestModel(t)

	updated, _ := m.Update(toolCallStartedMsg{name: "Read", input: []byte(`{"path":"a.go"}`)})
	m = updated.(*Model)
	updated, _ = m.Update(toolCallFinishedMsg{name: "Read", result: tool.Result{Content: "ok"}})
	m = updated.(*Model)

	if len(m.log) < 2 {
		t.Fatalf("expected at least 2 log entries, got %d", len(m.log))
	}
	last := m.log[len(m.log)-1]
	if last.kind != entryToolResult {
		t.Errorf("expected last entry to be a tool result, got kind %v", last.kind)
	}
}
