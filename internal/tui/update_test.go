package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/tool"
)

func newTestModel(t *testing.T) *Model {
	t.Helper()
	a := agent.New(nil, tool.NewRegistry())
	m := NewModel(a, nil)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return updated.(*Model)
}

func TestUpdate_PermissionRequestShowsPromptAndBlocksInput(t *testing.T) {
	m := newTestModel(t)
	respond := make(chan agent.Decision, 1)

	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"ls"}`, respond: respond})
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
	respond := make(chan agent.Decision, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"ls"}`, respond: respond})
	m = updated.(*Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = updated.(*Model)

	if m.pendingAsk != nil {
		t.Error("expected pendingAsk to be cleared after approval")
	}
	select {
	case v := <-respond:
		if v != agent.AllowOnce {
			t.Error("expected AllowOnce to be sent on approval")
		}
	default:
		t.Fatal("expected a value on the respond channel")
	}
}

func TestUpdate_DenyingPermissionSendsFalse(t *testing.T) {
	m := newTestModel(t)
	respond := make(chan agent.Decision, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"rm foo.go"}`, respond: respond})
	m = updated.(*Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m = updated.(*Model)

	if m.pendingAsk != nil {
		t.Error("expected pendingAsk to be cleared after denial")
	}
	select {
	case v := <-respond:
		if v != agent.Deny {
			t.Error("expected Deny to be sent on denial")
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

	updated, _ := m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"ls"}`)})
	m = updated.(*Model)
	updated, _ = m.Update(toolCallFinishedMsg{name: "Bash", result: tool.Result{Content: "ok"}})
	m = updated.(*Model)

	last := m.log[len(m.log)-1]
	if last.kind != entryTool {
		t.Fatalf("expected last entry to be a tool entry, got kind %v", last.kind)
	}
	if !last.finished || last.result != "ok" || last.status != toolDone {
		t.Errorf("expected the result to land on the call's entry, got %+v", last)
	}
	if len(m.log) != 2 {
		t.Errorf("expected call and result to share one entry, got %d entries", len(m.log))
	}
}

func TestUpdate_PermissionFlowUpdatesToolStatus(t *testing.T) {
	m := newTestModel(t)
	updated, _ := m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"rm x"}`)})
	m = updated.(*Model)
	respond := make(chan agent.Decision, 1)
	updated, _ = m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"rm x"}`, respond: respond})
	m = updated.(*Model)

	e := m.log[len(m.log)-1]
	if e.status != toolAwaiting {
		t.Fatalf("expected awaiting status, got %v", e.status)
	}
	if !strings.Contains(m.renderLog(), "waiting for approval") {
		t.Error("expected the tool block to show it is waiting for approval")
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m = updated.(*Model)
	updated, _ = m.Update(toolCallFinishedMsg{name: "Bash", result: tool.Result{Content: "user denied permission for this tool call", IsError: true}})
	m = updated.(*Model)
	if e.status != toolDenied {
		t.Errorf("expected denied status to survive the error result, got %v", e.status)
	}
}

func TestUpdate_AssistantTextIsShownAsMarkdown(t *testing.T) {
	m := newTestModel(t)
	updated, _ := m.Update(assistantTextMsg{text: "some **bold** text\n\n- item one\n- item two"})
	m = updated.(*Model)

	out := ansi.Strip(m.renderLog())
	if strings.Contains(out, "**bold**") {
		t.Error("expected markdown emphasis markers to be rendered away")
	}
	if !strings.Contains(out, "• item one") {
		t.Errorf("expected list items to render as bullets, got:\n%s", out)
	}
}

func TestRenderTool_CapsLongOutput(t *testing.T) {
	e := &logEntry{kind: entryTool, toolName: "Bash", toolInput: []byte(`{"command":"seq 100"}`), finished: true, status: toolDone}
	var sb strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&sb, "%d\n", i)
	}
	e.result = sb.String()

	out := ansi.Strip(renderTool(e, 80))
	if !strings.Contains(out, "$ seq 100") {
		t.Error("expected the command to be shown")
	}
	if !strings.Contains(out, "… +88 lines") {
		t.Errorf("expected output capped at %d lines, got:\n%s", maxResultLines, out)
	}
}

func TestRenderTool_StripsEscapeSequences(t *testing.T) {
	e := &logEntry{kind: entryTool, toolName: "Bash", finished: true, status: toolDone, result: "\x1b[2J\x1b[31mred\x1b[0m"}
	if strings.Contains(renderTool(e, 80), "\x1b[2J") {
		t.Error("expected escape sequences from tool output to be stripped")
	}
}

func fillLog(m *Model, n int) {
	for i := 0; i < n; i++ {
		m.addEntry(&logEntry{kind: entrySystem, text: "line"})
	}
}

func TestUpdate_ScrollKeysMoveViewport(t *testing.T) {
	m := newTestModel(t)
	fillLog(m, 100)
	if !m.viewport.AtBottom() {
		t.Fatal("expected to start at the bottom")
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = updated.(*Model)
	if m.viewport.AtBottom() {
		t.Error("expected PgUp to scroll away from the bottom")
	}

	offset := m.viewport.YOffset
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(*Model)
	if m.viewport.YOffset != offset-1 {
		t.Errorf("expected Up to scroll one line, offset %d -> %d", offset, m.viewport.YOffset)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})
	m = updated.(*Model)
	if !m.viewport.AtBottom() {
		t.Error("expected Ctrl+End to jump to the bottom")
	}
}

func TestUpdate_ScrollKeysWorkWhilePermissionPending(t *testing.T) {
	m := newTestModel(t)
	fillLog(m, 100)
	respond := make(chan agent.Decision, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"ls"}`, respond: respond})
	m = updated.(*Model)

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = updated.(*Model)
	if m.viewport.AtBottom() {
		t.Error("expected PgUp to scroll while a permission prompt is pending")
	}
	if m.pendingAsk == nil {
		t.Error("expected scrolling to leave the permission prompt pending")
	}
}

func TestUpdate_NewOutputDoesNotYankScrolledView(t *testing.T) {
	m := newTestModel(t)
	fillLog(m, 100)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m = updated.(*Model)
	offset := m.viewport.YOffset

	updated, _ = m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"ls"}`)})
	m = updated.(*Model)
	if m.viewport.YOffset != offset {
		t.Errorf("expected offset to stay at %d while scrolled up, got %d", offset, m.viewport.YOffset)
	}
}

func TestUpdate_NewOutputFollowsWhenAtBottom(t *testing.T) {
	m := newTestModel(t)
	fillLog(m, 100)

	updated, _ := m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"ls"}`)})
	m = updated.(*Model)
	if !m.viewport.AtBottom() {
		t.Error("expected the view to keep following new output when at the bottom")
	}
}

func TestUpdate_MouseWheelScrolls(t *testing.T) {
	m := newTestModel(t)
	fillLog(m, 100)

	updated, _ := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	m = updated.(*Model)
	if m.viewport.AtBottom() {
		t.Error("expected wheel up to scroll away from the bottom")
	}
}

func askPermission(t *testing.T, m *Model, canRemember bool) (*Model, chan agent.Decision) {
	t.Helper()
	respond := make(chan agent.Decision, 1)
	updated, _ := m.Update(permissionRequestMsg{toolName: "Bash", description: `{"command":"ls"}`, canRemember: canRemember, respond: respond})
	return updated.(*Model), respond
}

func TestUpdate_SessionShortcutSendsAllowSession(t *testing.T) {
	m, respond := askPermission(t, newTestModel(t), true)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	m = updated.(*Model)

	if got := <-respond; got != agent.AllowSession {
		t.Errorf("decision = %v, want AllowSession", got)
	}
	if m.pendingAsk != nil {
		t.Error("expected the prompt to close")
	}
}

func TestUpdate_SessionOptionIsHiddenWhenItCannotBeRemembered(t *testing.T) {
	m, respond := askPermission(t, newTestModel(t), false)

	if strings.Contains(m.View(), "don't ask again") {
		t.Error("the session option should not be offered")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	select {
	case <-respond:
		t.Error("the a key should do nothing without the option")
	default:
	}
}

func TestUpdate_MenuArrowsAndEnterChoose(t *testing.T) {
	m, respond := askPermission(t, newTestModel(t), true)
	if !strings.Contains(m.View(), "don't ask again") {
		t.Error("expected the menu in the view")
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(*Model)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	if got := <-respond; got != agent.AllowSession {
		t.Errorf("decision = %v, want AllowSession", got)
	}
}

func TestUpdate_EscDeniesAndMenuReleasesItsSpace(t *testing.T) {
	m := newTestModel(t)
	before := m.viewport.Height
	m, respond := askPermission(t, m, true)
	if m.viewport.Height >= before {
		t.Errorf("viewport height %d should shrink below %d while the menu is open", m.viewport.Height, before)
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(*Model)

	if got := <-respond; got != agent.Deny {
		t.Errorf("decision = %v, want Deny", got)
	}
	if m.viewport.Height != before {
		t.Errorf("viewport height = %d, want %d after closing", m.viewport.Height, before)
	}
}
