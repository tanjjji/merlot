package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/session"
)

const resumeWorkDir = "/work/repo"

var (
	ollamaModel     = session.Model{Provider: "ollama", Name: "qwen3-coder", API: config.APIOpenAI}
	openrouterModel = session.Model{Provider: "openrouter", Name: "qwen3-coder", API: config.APIOpenAI}
	anthropicModel  = session.Model{Provider: "anthropic", Name: "claude-opus-5-5", API: config.APIAnthropic}
)

func newResumeSwitcher(t *testing.T) (*switcher, *agent.Agent, string) {
	t.Helper()
	s, a := newTestSwitcher(t)
	root := t.TempDir()
	s.sessions = session.NewWriter(root, resumeWorkDir)
	a.Recorder = s.sessions
	if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
		t.Fatal(err)
	}
	return s, a, root
}

func savedSession(t *testing.T, root string, model session.Model, modified time.Time, msgs ...message.Message) (id, path string) {
	t.Helper()
	w := session.NewWriter(root, resumeWorkDir)
	w.SetModel(model)
	for _, m := range msgs {
		var usage *provider.Usage
		if m.Role == message.RoleAssistant {
			usage = &provider.Usage{InputTokens: 10, OutputTokens: 1}
		}
		if err := w.Record(m, usage); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	path = filepath.Join(w.Dir(), w.ID()+".jsonl")
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	return w.ID(), path
}

func say(role message.Role, text string) message.Message {
	return message.Message{Role: role, Content: []message.ContentBlock{message.TextBlock{Text: text}}}
}

func TestResume_SessionsOff(t *testing.T) {
	s, _, root := newResumeSwitcher(t)
	_, err := resumeSession(s, nil, root, resumeWorkDir, "")
	if err == nil || !strings.Contains(err.Error(), "sessions.enabled") {
		t.Errorf("err = %v, want one pointing at sessions.enabled", err)
	}
}

func TestResume_NothingSavedStartsANewSession(t *testing.T) {
	s, a, root := newResumeSwitcher(t)
	r, err := resumeSession(s, s.sessions, root, resumeWorkDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.restored || !strings.Contains(r.notice, "starting a new one") || len(a.History) != 0 {
		t.Errorf("resumed = %+v, history = %d", r, len(a.History))
	}
}

func TestResume_LatestActivityContinuesInTheSameFile(t *testing.T) {
	s, a, root := newResumeSwitcher(t)
	base := time.Now().Add(-time.Hour)
	_, oldPath := savedSession(t, root, openrouterModel, base.Add(-time.Hour), say(message.RoleUser, "old"), say(message.RoleAssistant, "old reply"))
	id, path := savedSession(t, root, openrouterModel, base, say(message.RoleUser, "hi"), say(message.RoleAssistant, "hello"))
	oldBefore, _ := os.ReadFile(oldPath)

	r, err := resumeSession(s, s.sessions, root, resumeWorkDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !r.restored || r.notice != "resumed session "+id+" · 2 messages" || len(r.warnings) != 0 {
		t.Errorf("resumed = %+v", r)
	}
	if len(a.History) != 2 || a.History[1].Text() != "hello" {
		t.Errorf("history = %+v", a.History)
	}
	if snap := a.Snapshot(); snap.SessionUsage != (agent.Usage{InputTokens: 10, OutputTokens: 1}) || snap.LastUsageMessages != 2 {
		t.Errorf("usage = %+v covering %d", snap.SessionUsage, snap.LastUsageMessages)
	}

	if err := s.sessions.Record(say(message.RoleUser, "more"), nil); err != nil {
		t.Fatal(err)
	}
	s.sessions.Close()
	lines := sessionLines(t, path)
	if len(lines) != 5 || lines[3]["type"] != "model" || lines[3]["provider"] != "ollama" || lines[4]["type"] != "message" {
		t.Errorf("lines = %v, want header, 2 messages, the switch to ollama and the new message", lines)
	}
	if oldAfter, _ := os.ReadFile(oldPath); string(oldAfter) != string(oldBefore) {
		t.Error("the older session was modified")
	}
}

func TestResume_ByIDPrefix(t *testing.T) {
	s, a, root := newResumeSwitcher(t)
	now := time.Now()
	id, _ := savedSession(t, root, ollamaModel, now.Add(-2*time.Hour), say(message.RoleUser, "pick me"))
	savedSession(t, root, ollamaModel, now.Add(-time.Hour), say(message.RoleUser, "latest"))

	if _, err := resumeSession(s, s.sessions, root, resumeWorkDir, id[len(id)-6:]); err == nil || !strings.Contains(err.Error(), "no saved session") {
		t.Errorf("suffix err = %v, want not found", err)
	}
	r, err := resumeSession(s, s.sessions, root, resumeWorkDir, id[:len(id)-3])
	if err != nil {
		t.Fatal(err)
	}
	if !r.restored || len(a.History) != 1 || a.History[0].Text() != "pick me" {
		t.Errorf("resumed = %+v, history = %+v", r, a.History)
	}
}

func TestResume_DifferentAPIFailsAndChangesNothing(t *testing.T) {
	s, a, root := newResumeSwitcher(t)
	a.History = someHistory()
	id, path := savedSession(t, root, anthropicModel, time.Now(), say(message.RoleUser, "hi"))
	before, _ := os.ReadFile(path)

	_, err := resumeSession(s, s.sessions, root, resumeWorkDir, "")
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{id, "api anthropic (anthropic/claude-opus-5-5)", "ollama/qwen3-coder uses api openai", "/model"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	}
	if len(a.History) != 1 || a.History[0].Text() != "hi" {
		t.Errorf("history changed: %+v", a.History)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the session file was modified")
	}
}

func TestResume_ClosesAToolCallLeftRunning(t *testing.T) {
	s, a, root := newResumeSwitcher(t)
	pending := message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{
		message.ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"sleep 100"}`)},
	}}
	_, path := savedSession(t, root, ollamaModel, time.Now(), say(message.RoleUser, "go"), pending)

	r, err := resumeSession(s, s.sessions, root, resumeWorkDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.warnings) != 1 || !strings.Contains(r.warnings[0], "1 tool call was running") {
		t.Errorf("warnings = %q", r.warnings)
	}
	if len(a.History) != 3 {
		t.Fatalf("history = %d messages, want the results message added", len(a.History))
	}
	s.sessions.Close()
	lines := sessionLines(t, path)
	last := lines[len(lines)-1]["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
	if last["type"] != "tool_result" || last["content"] != agent.InterruptedResult || last["is_error"] != true {
		t.Errorf("last line = %v, want the interrupted result recorded", last)
	}
}
