package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

func assistantText(text string) message.Message {
	return message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: text}}}
}

func recordSession(t *testing.T, root string, model Model, msgs ...message.Message) string {
	t.Helper()
	w := NewWriter(root, workDir)
	w.SetModel(model)
	for i, m := range msgs {
		var usage *provider.Usage
		if m.Role == message.RoleAssistant {
			usage = &provider.Usage{InputTokens: 100 * (i + 1), OutputTokens: i + 1}
		}
		if err := w.Record(m, usage); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(w.Dir(), w.id+fileExt)
}

func writeRaw(t *testing.T, root, name, content string) string {
	t.Helper()
	dir := filepath.Join(root, projectKey(workDir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+fileExt)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func header(id, dir string) string {
	return `{"type":"session","version":1,"id":"` + id + `","created_at":"2026-12-18T10:00:00Z","work_dir":"` + dir + `","provider":"anthropic","model":"claude-opus-5-5","api":"anthropic"}` + "\n"
}

func setModified(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestLoad_RebuildsTheConversation(t *testing.T) {
	root := t.TempDir()
	msgs := []message.Message{
		userText("hi"),
		{Role: message.RoleAssistant, Content: []message.ContentBlock{
			message.ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Signature: "sig"},
		}},
		{Role: message.RoleUser, Content: []message.ContentBlock{message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "a.go"}}},
		assistantText("done"),
		userText("thanks"),
	}
	w := NewWriter(root, workDir)
	w.SetModel(opus)
	for i, m := range msgs {
		var usage *provider.Usage
		if m.Role == message.RoleAssistant {
			usage = &provider.Usage{InputTokens: 100 * (i + 1), OutputTokens: i + 1}
		}
		if i == 3 {
			w.SetModel(sonnet)
		}
		if err := w.Record(m, usage); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	path := filepath.Join(w.Dir(), w.id+fileExt)

	tr, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if tr.ID != w.id || tr.Path != path || tr.WorkDir != workDir || tr.CreatedAt.IsZero() || tr.Modified.IsZero() {
		t.Errorf("info = %+v, created %v", tr.Info, tr.CreatedAt)
	}
	if tr.Model != sonnet {
		t.Errorf("model = %+v, want the last one, %+v", tr.Model, sonnet)
	}
	if !reflect.DeepEqual(tr.Messages, msgs) {
		t.Errorf("messages = %+v\nwant %+v", tr.Messages, msgs)
	}
	if want := (provider.Usage{InputTokens: 400, OutputTokens: 4}); tr.LastUsage != want || tr.LastUsageMessages != 4 {
		t.Errorf("last usage = %+v covering %d, want %+v covering 4", tr.LastUsage, tr.LastUsageMessages, want)
	}
	if want := (provider.Usage{InputTokens: 600, OutputTokens: 6}); tr.SessionUsage != want {
		t.Errorf("session usage = %+v, want %+v", tr.SessionUsage, want)
	}
	if len(tr.Warnings) != 0 {
		t.Errorf("warnings = %q", tr.Warnings)
	}
}

func TestLoad_DropsAnUnfinishedLastLineAndContinueCutsIt(t *testing.T) {
	root := t.TempDir()
	path := recordSession(t, root, opus, userText("hi"), assistantText("hello"))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"message","at":"2026-12-18T10:00:00Z","message":{"role":"us`)
	f.Close()

	tr, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Messages) != 2 || len(tr.Warnings) != 1 || !strings.Contains(tr.Warnings[0], "unfinished last line") {
		t.Fatalf("messages = %d, warnings = %q", len(tr.Messages), tr.Warnings)
	}

	w := NewWriter(root, workDir)
	if err := w.Continue(tr); err != nil {
		t.Fatal(err)
	}
	if err := w.Record(userText("again"), nil); err != nil {
		t.Fatal(err)
	}
	w.Close()

	again, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Warnings) != 0 || len(again.Messages) != 3 || again.Messages[2].Text() != "again" {
		t.Errorf("after continue: messages = %+v, warnings = %q", again.Messages, again.Warnings)
	}
}

func TestLoad_RejectsDamagedFiles(t *testing.T) {
	msg := `{"type":"message","at":"2026-12-18T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"hi"}]}}` + "\n"
	cases := map[string]struct{ content, want string }{
		"empty":                 {"", "no session header"},
		"only a partial header": {`{"type":"session"`, "no session header"},
		"no header":             {msg, "line 1: expected a session header"},
		"newer version":         {strings.Replace(header("s", workDir), `"version":1`, `"version":2`, 1) + msg, "line 1: version 2 is not supported"},
		"broken middle line":    {header("s", workDir) + "{oops\n" + msg, "line 2:"},
		"unknown line type":     {header("s", workDir) + `{"type":"note"}` + "\n", `line 2: unknown line type "note"`},
		"second header":         {header("s", workDir) + header("t", workDir), "line 2: session header after the first line"},
		"message without body":  {header("s", workDir) + `{"type":"message"}` + "\n", "line 2: message line without a message"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeRaw(t, t.TempDir(), "s", tc.content)
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestList_LatestAndFind(t *testing.T) {
	root := t.TempDir()
	base := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	older := writeRaw(t, root, "20261210-090000-aaaaaa", header("20261210-090000-aaaaaa", workDir))
	newer := writeRaw(t, root, "20261217-090000-bbbbbb", header("20261217-090000-bbbbbb", workDir))
	resumed := writeRaw(t, root, "20261201-090000-cccccc", header("20261201-090000-cccccc", workDir))
	writeRaw(t, root, "20261218-090000-dddddd", header("20261218-090000-dddddd", "/home/someone/other"))
	writeRaw(t, root, "broken", "not json\n")
	setModified(t, older, base)
	setModified(t, newer, base.Add(time.Hour))
	setModified(t, resumed, base.Add(2*time.Hour))

	all, err := List(root, workDir)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range all {
		ids = append(ids, s.ID)
	}
	if want := []string{"20261201-090000-cccccc", "20261217-090000-bbbbbb", "20261210-090000-aaaaaa"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("ids = %v, want most recent activity first: %v", ids, want)
	}

	latest, found, err := Latest(root, workDir)
	if err != nil || !found || latest.Path != resumed {
		t.Errorf("latest = %+v found=%v err=%v, want %s", latest, found, err, resumed)
	}

	finds := map[string]string{
		"20261217-090000-bbbbbb": newer,
		"20261210":               older,
		"202612":                 "matches 3 sessions",
		"2025":                   "no saved session",
		"20261218":               "no saved session",
	}
	for id, want := range finds {
		got, err := Find(root, workDir, id)
		switch {
		case strings.HasPrefix(want, "/"):
			if err != nil || got.Path != want {
				t.Errorf("Find(%q) = %+v, %v; want %s", id, got, err, want)
			}
		case err == nil || !strings.Contains(err.Error(), want):
			t.Errorf("Find(%q) err = %v, want one containing %q", id, err, want)
		}
	}
}

func TestList_NoSessionsYet(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	all, err := List(root, workDir)
	if err != nil || len(all) != 0 {
		t.Errorf("all = %v, err = %v", all, err)
	}
	if _, found, err := Latest(root, workDir); found || err != nil {
		t.Errorf("found = %v, err = %v", found, err)
	}
}

func TestContinue_AppendsToTheSameFileAndRecordsAModelChange(t *testing.T) {
	root := t.TempDir()
	path := recordSession(t, root, opus, userText("hi"), assistantText("hello"))
	tr, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	w := NewWriter(root, workDir)
	w.SetModel(sonnet)
	if err := w.Continue(tr); err != nil {
		t.Fatal(err)
	}
	w.SetModel(sonnet)
	if err := w.Record(userText("more"), nil); err != nil {
		t.Fatal(err)
	}
	w.Close()

	if files := sessionFiles(t, root); len(files) != 1 {
		t.Fatalf("got %d files, want the resumed one only", len(files))
	}
	lines := readLines(t, path)
	if len(lines) != 5 || lines[3].Type != "model" || lines[3].Model != sonnet.Name || lines[4].Message.Text() != "more" {
		t.Errorf("lines = %+v, want header, 2 messages, a model change and the new message", lines)
	}
}
