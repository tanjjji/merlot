package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/tui"
)

func newManager(t *testing.T) (*sessionManager, *agent.Agent) {
	t.Helper()
	s, a, root := newResumeSwitcher(t)
	return &sessionManager{sw: s, writer: s.sessions, root: root, workDir: resumeWorkDir}, a
}

func TestSessionManager_ListsSessionsAndMarksTheCurrentOne(t *testing.T) {
	m, _ := newManager(t)
	now := time.Now()
	oldID, _ := savedSession(t, m.root, openrouterModel, now.Add(-2*time.Hour),
		say(message.RoleAssistant, "odd start"), say(message.RoleUser, "  \n"), say(message.RoleUser, "fix the build\nand the tests"))
	newID, _ := savedSession(t, m.root, ollamaModel, now.Add(-time.Hour), say(message.RoleUser, "hello"), say(message.RoleAssistant, "hi"))
	writeProjectFile(t, m.writer.Dir(), "damaged.jsonl", header("damaged")+"{oops\n")

	if id, saved := m.Current(); saved || id == "" {
		t.Errorf("current = %q saved=%v, want an unsaved id", id, saved)
	}
	if _, err := m.Resume(oldID); err != nil {
		t.Fatal(err)
	}

	entries, err := m.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v, want the two readable sessions", entries)
	}
	resumed, newest := entries[0], entries[1]
	if newest.ID != newID || newest.Current || newest.Messages != 2 || newest.Prompt != "hello" || newest.Provider != "ollama" || newest.Model != "qwen3-coder" {
		t.Errorf("newest = %+v", newest)
	}
	if resumed.ID != oldID || !resumed.Current || resumed.Messages != 3 || resumed.Prompt != "fix the build" || resumed.Provider != "ollama" {
		t.Errorf("resumed = %+v, want it first (the model switch on resume is activity), current, with its first non-empty prompt line", resumed)
	}
	if id, saved := m.Current(); !saved || id != oldID {
		t.Errorf("current = %q saved=%v, want %s", id, saved, oldID)
	}
}

func header(id string) string {
	return `{"type":"session","version":1,"id":"` + id + `","created_at":"2026-12-18T10:00:00Z","work_dir":"` + resumeWorkDir + `","provider":"ollama","model":"qwen3-coder","api":"openai"}` + "\n"
}

func TestSessionManager_Resume(t *testing.T) {
	m, a := newManager(t)
	now := time.Now()
	firstID, _ := savedSession(t, m.root, ollamaModel, now.Add(-time.Hour), say(message.RoleUser, "first"))
	secondID, _ := savedSession(t, m.root, ollamaModel, now, say(message.RoleUser, "second"), say(message.RoleAssistant, "ok"))
	otherID, _ := savedSession(t, m.root, anthropicModel, now, say(message.RoleUser, "other api"))

	r, err := m.Resume(firstID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Restored || r.Notice != "resumed session "+firstID+" · 1 message" || a.History[0].Text() != "first" {
		t.Errorf("first resume = %+v, history %+v", r, a.History)
	}

	r, err = m.Resume(firstID[:len(firstID)-2])
	if err != nil || r.Restored || r.Notice != "already in session "+firstID {
		t.Errorf("resuming the current session = %+v, %v", r, err)
	}

	if _, err := m.Resume(otherID); err == nil || !strings.Contains(err.Error(), "api anthropic") {
		t.Errorf("other api err = %v", err)
	}
	if len(a.History) != 1 || a.History[0].Text() != "first" {
		t.Errorf("history changed after a failed resume: %+v", a.History)
	}

	r, err = m.Resume(secondID)
	if err != nil || !r.Restored || len(a.History) != 2 {
		t.Fatalf("second resume = %+v, %v, history %d", r, err, len(a.History))
	}
	if id, _ := m.Current(); id != secondID {
		t.Errorf("current = %s, want %s", id, secondID)
	}
}

func TestSessionManager_NewStartsAFreshSession(t *testing.T) {
	m, a := newManager(t)
	id, path := savedSession(t, m.root, ollamaModel, time.Now(), say(message.RoleUser, "hi"), say(message.RoleAssistant, "hello"))
	if _, err := m.Resume(id); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	notice, err := m.New()
	if err != nil || notice == "" {
		t.Fatalf("notice = %q, err = %v", notice, err)
	}
	snap := a.Snapshot()
	if len(snap.Messages) != 0 || snap.SessionUsage != (agent.Usage{}) {
		t.Errorf("after /new: %d messages, usage %+v", len(snap.Messages), snap.SessionUsage)
	}
	if newID, saved := m.Current(); saved || newID == id {
		t.Errorf("current = %s saved=%v, want a new unsaved id", newID, saved)
	}

	if err := m.writer.Record(say(message.RoleUser, "fresh"), nil); err != nil {
		t.Fatal(err)
	}
	m.writer.Close()
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the previous session file changed after /new")
	}
	entries, _ := m.Sessions()
	if len(entries) != 2 {
		t.Errorf("got %d sessions, want the old one and the new one", len(entries))
	}
}

var _ tui.SessionManager = (*sessionManager)(nil)
