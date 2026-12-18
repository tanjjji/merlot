package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/tool"
)

type fakeSessions struct {
	agent     *agent.Agent
	entries   []SessionEntry
	current   string
	saved     bool
	resumed   []string
	resumeErr error
	news      int
}

func (f *fakeSessions) Sessions() ([]SessionEntry, error) { return f.entries, nil }

func (f *fakeSessions) Current() (string, bool) { return f.current, f.saved }

func (f *fakeSessions) Resume(id string) (ResumeResult, error) {
	f.resumed = append(f.resumed, id)
	if f.resumeErr != nil {
		return ResumeResult{}, f.resumeErr
	}
	if f.saved && id == f.current {
		return ResumeResult{Notice: "already in session " + id}, nil
	}
	f.current, f.saved = id, true
	f.agent.Restore(agent.Restored{
		Messages: []message.Message{
			{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "restored question"}}},
			{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: "restored answer"}}},
		},
		SessionUsage: agent.Usage{InputTokens: 900, OutputTokens: 40},
	})
	return ResumeResult{Notice: "resumed session " + id + " · 2 messages", Warnings: []string{"a warning"}, Restored: true}, nil
}

func (f *fakeSessions) New() (string, error) {
	f.news++
	f.current, f.saved = "fresh", false
	f.agent.NewSession()
	return "started a new session", nil
}

func newSessionsModel(t *testing.T) (*Model, *fakeSessions) {
	t.Helper()
	a := agent.New(nil, tool.NewRegistry())
	when := time.Date(2026, 12, 18, 9, 30, 0, 0, time.Local)
	f := &fakeSessions{agent: a, current: "20261218-100000-cccccc", entries: []SessionEntry{
		{ID: "20261218-100000-cccccc", Modified: when.Add(time.Hour), Provider: "ollama", Model: "qwen3-coder", Messages: 4, Prompt: "fix the build", Current: true},
		{ID: "20261217-090000-bbbbbb", Modified: when, Provider: "anthropic", Model: "claude-opus-5-5", Messages: 1, Prompt: "write the README"},
	}}
	m := NewModel(a, nil)
	m.SetSessions(f)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return updated.(*Model), f
}

func logTexts(m *Model) []string {
	var out []string
	for _, e := range m.log {
		out = append(out, e.text)
	}
	return out
}

func TestResume_PickerListsSessionsAndResumesTheChosenOne(t *testing.T) {
	m, f := newSessionsModel(t)
	m.addEntry(&logEntry{kind: entryUser, text: "old conversation"})

	m = typeAndEnter(t, m, "/resume")
	if m.sessionPicker == nil || m.acceptingInput() {
		t.Fatal("expected the session picker to open and block input")
	}
	if m.sessionPicker.cursor != 0 {
		t.Errorf("cursor = %d, want it on the current session", m.sessionPicker.cursor)
	}
	screen := ansi.Strip(m.View())
	for _, want := range []string{"Resume a session", "● 2026-12-18 10:30 · qwen3-coder — ollama · 4 messages · fix the build", "2026-12-18 09:30 · claude-opus-5-5 — anthropic · 1 message · write the README", "choose a session"} {
		if !strings.Contains(screen, want) {
			t.Errorf("expected %q on screen:\n%s", want, screen)
		}
	}

	m = press(t, m, tea.KeyDown)
	m = press(t, m, tea.KeyEnter)

	if m.sessionPicker != nil || len(f.resumed) != 1 || f.resumed[0] != "20261217-090000-bbbbbb" {
		t.Fatalf("picker=%v resumed=%v", m.sessionPicker, f.resumed)
	}
	texts := logTexts(m)
	if len(texts) != 5 || texts[0] != helpText || texts[1] != "restored question" || texts[2] != "restored answer" ||
		texts[3] != "resumed session 20261217-090000-bbbbbb · 2 messages" || texts[4] != "a warning" {
		t.Errorf("log = %q, want the help line, the restored conversation, the notice and the warning", texts)
	}
	if m.usage != (agent.Usage{InputTokens: 900, OutputTokens: 40}) || !m.viewport.AtBottom() {
		t.Errorf("usage = %+v, at bottom = %v", m.usage, m.viewport.AtBottom())
	}
	if h := strings.Join(headerText(m), "\n"); !strings.Contains(h, "session: 20261217-090000-bbbbbb") {
		t.Errorf("header does not show the resumed id:\n%s", h)
	}
}

func TestResume_EscClosesThePicker(t *testing.T) {
	m, f := newSessionsModel(t)
	m = typeAndEnter(t, m, "/resume")
	m = press(t, m, tea.KeyEsc)
	if m.sessionPicker != nil || len(f.resumed) != 0 || !m.acceptingInput() {
		t.Errorf("picker=%v resumed=%v", m.sessionPicker, f.resumed)
	}
}

func TestResume_ByIDAndCurrentSession(t *testing.T) {
	m, f := newSessionsModel(t)
	f.saved = true
	m.addEntry(&logEntry{kind: entryUser, text: "keep me"})

	m = typeAndEnter(t, m, "/resume 20261218-100000-cccccc")
	if e := lastEntry(m); e.kind != entrySystem || e.text != "already in session 20261218-100000-cccccc" {
		t.Errorf("last entry = %+v", e)
	}
	if !strings.Contains(strings.Join(logTexts(m), "\n"), "keep me") {
		t.Error("the log was cleared without a resume")
	}

	m = typeAndEnter(t, m, "/resume 20261217")
	if len(f.resumed) != 2 || f.resumed[1] != "20261217" || lastEntry(m).text != "a warning" {
		t.Errorf("resumed = %v, last = %+v", f.resumed, lastEntry(m))
	}
}

func TestResume_ErrorKeepsTheConversation(t *testing.T) {
	m, f := newSessionsModel(t)
	f.resumeErr = errors.New("session x was recorded with api anthropic")
	m.addEntry(&logEntry{kind: entryUser, text: "keep me"})
	before := len(m.log)

	m = typeAndEnter(t, m, "/resume x")

	if len(m.log) != before+1 || lastEntry(m).kind != entryError || !strings.Contains(lastEntry(m).text, "api anthropic") {
		t.Errorf("log = %q", logTexts(m))
	}
}

func TestNew_ClearsTheScreenAndTheTotals(t *testing.T) {
	m, f := newSessionsModel(t)
	m = typeAndEnter(t, m, "/resume 20261217-090000-bbbbbb")

	m = typeAndEnter(t, m, "/new")

	if f.news != 1 {
		t.Fatalf("New called %d times", f.news)
	}
	if texts := logTexts(m); len(texts) != 2 || texts[0] != helpText || texts[1] != "started a new session" {
		t.Errorf("log = %q", texts)
	}
	if m.usage != (agent.Usage{}) {
		t.Errorf("usage = %+v, want zero", m.usage)
	}
	if h := strings.Join(headerText(m), "\n"); !strings.Contains(h, "session: new") {
		t.Errorf("header should show an unsaved session:\n%s", h)
	}
}

func TestSessionCommands_Errors(t *testing.T) {
	cases := map[string]string{
		"/resume a b": resumeUsage,
		"/new now":    newUsage,
	}
	for input, want := range cases {
		m, _ := newSessionsModel(t)
		m = typeAndEnter(t, m, input)
		if e := lastEntry(m); e.kind != entryError || e.text != want {
			t.Errorf("%s: last entry = %+v, want %q", input, e, want)
		}
	}

	for _, input := range []string{"/resume", "/new"} {
		m := newTestModel(t)
		m = typeAndEnter(t, m, input)
		if e := lastEntry(m); e.kind != entryError || e.text != sessionsOff {
			t.Errorf("%s without sessions: last entry = %+v", input, e)
		}
	}
}

func TestResume_NoSavedSessions(t *testing.T) {
	m, f := newSessionsModel(t)
	f.entries = nil
	m = typeAndEnter(t, m, "/resume")
	if m.sessionPicker != nil || lastEntry(m).text != "no saved sessions for this project yet" {
		t.Errorf("picker=%v last=%+v", m.sessionPicker, lastEntry(m))
	}
}

func TestHeader_HidesTheSessionWithoutAManager(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	if h := strings.Join(headerText(m), "\n"); strings.Contains(h, "session:") {
		t.Errorf("header mentions a session without a manager:\n%s", h)
	}
}
