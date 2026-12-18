package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

const workDir = "/home/someone/project"

var (
	opus   = Model{Provider: "anthropic", Name: "claude-opus-5-5", API: "anthropic"}
	sonnet = Model{Provider: "anthropic", Name: "claude-sonnet-5-5", API: "anthropic"}
)

func userText(text string) message.Message {
	return message.Message{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: text}}}
}

type line struct {
	Type      string           `json:"type"`
	Version   int              `json:"version"`
	ID        string           `json:"id"`
	CreatedAt string           `json:"created_at"`
	At        string           `json:"at"`
	WorkDir   string           `json:"work_dir"`
	Provider  string           `json:"provider"`
	Model     string           `json:"model"`
	API       string           `json:"api"`
	Message   *message.Message `json:"message"`
	Usage     *usageJSON       `json:"usage"`
}

func sessionFiles(t *testing.T, root string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, projectKey(workDir), "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func readLines(t *testing.T, path string) []line {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Errorf("file does not end with a newline:\n%s", raw)
	}
	var lines []line
	for _, text := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		var l line
		if err := json.Unmarshal([]byte(text), &l); err != nil {
			t.Fatalf("invalid line %s: %v", text, err)
		}
		lines = append(lines, l)
	}
	return lines
}

func TestWriter_CreatesNothingBeforeTheFirstMessage(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	w := NewWriter(root, workDir)
	w.SetModel(opus)
	w.Rotate()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("expected no sessions dir, stat err = %v", err)
	}
}

func TestWriter_RecordsTheConversation(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	w := NewWriter(root, workDir)
	w.SetModel(opus)

	assistant := message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{
		message.TextBlock{Text: "listing"},
		message.ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`)},
	}}
	results := message.Message{Role: message.RoleUser, Content: []message.ContentBlock{
		message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "a.go"},
	}}
	steps := []func() error{
		func() error { return w.Record(userText("list <files>"), nil) },
		func() error { return w.Record(assistant, &provider.Usage{InputTokens: 120, OutputTokens: 8}) },
		func() error { w.SetModel(opus); return nil },
		func() error { w.SetModel(sonnet); return nil },
		func() error { return w.Record(results, nil) },
	}
	for i, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	files := sessionFiles(t, root)
	if len(files) != 1 {
		t.Fatalf("got %d session files, want 1", len(files))
	}
	if info, _ := os.Stat(files[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %o, want 600", info.Mode().Perm())
	}
	if info, _ := os.Stat(filepath.Dir(files[0])); info.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %o, want 700", info.Mode().Perm())
	}
	if raw, _ := os.ReadFile(files[0]); !strings.Contains(string(raw), "list <files>") {
		t.Errorf("expected HTML characters to be written as-is:\n%s", raw)
	}

	lines := readLines(t, files[0])
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want header, 3 messages and 1 model change: %+v", len(lines), lines)
	}

	h := lines[0]
	id := strings.TrimSuffix(filepath.Base(files[0]), ".jsonl")
	if h.Type != "session" || h.Version != Version || h.ID != id || h.WorkDir != workDir || h.CreatedAt == "" {
		t.Errorf("header = %+v", h)
	}
	if h.Provider != opus.Provider || h.Model != opus.Name || h.API != opus.API {
		t.Errorf("header model = %s/%s (%s), want %+v", h.Provider, h.Model, h.API, opus)
	}

	wantMessages := map[int]message.Message{1: userText("list <files>"), 2: assistant, 4: results}
	for i, want := range wantMessages {
		l := lines[i]
		if l.Type != "message" || l.At == "" || l.Message == nil || !reflect.DeepEqual(*l.Message, want) {
			t.Errorf("line %d = %+v, want message %+v", i, l, want)
		}
	}
	if lines[1].Usage != nil || lines[4].Usage != nil {
		t.Error("expected usage only on the model's reply")
	}
	if u := lines[2].Usage; u == nil || *u != (usageJSON{InputTokens: 120, OutputTokens: 8}) {
		t.Errorf("usage = %+v", u)
	}

	m := lines[3]
	if m.Type != "model" || m.At == "" || m.Provider != sonnet.Provider || m.Model != sonnet.Name || m.API != sonnet.API {
		t.Errorf("model line = %+v, want %+v", m, sonnet)
	}
}

func TestWriter_ModelChosenBeforeTheFirstMessageGoesInTheHeader(t *testing.T) {
	root := t.TempDir()
	w := NewWriter(root, workDir)
	w.SetModel(opus)
	w.SetModel(sonnet)
	if err := w.Record(userText("hi"), nil); err != nil {
		t.Fatal(err)
	}
	w.Close()

	lines := readLines(t, sessionFiles(t, root)[0])
	if len(lines) != 2 || lines[0].Model != sonnet.Name || lines[1].Type != "message" {
		t.Errorf("lines = %+v, want a header naming %s and one message", lines, sonnet.Name)
	}
}

func TestWriter_RotateStartsANewFile(t *testing.T) {
	root := t.TempDir()
	w := NewWriter(root, workDir)
	w.SetModel(opus)
	if err := w.Record(userText("first"), nil); err != nil {
		t.Fatal(err)
	}
	w.Rotate()
	w.SetModel(Model{Provider: "ollama", Name: "qwen3-coder", API: "openai"})
	if err := w.Record(userText("second"), nil); err != nil {
		t.Fatal(err)
	}
	w.Close()

	files := sessionFiles(t, root)
	if len(files) != 2 {
		t.Fatalf("got %d files, want 2", len(files))
	}
	var apis []string
	for _, f := range files {
		lines := readLines(t, f)
		if len(lines) != 2 {
			t.Errorf("%s: got %d lines, want a header and one message", f, len(lines))
		}
		apis = append(apis, lines[0].API)
	}
	if apis[0] == apis[1] {
		t.Errorf("both files record api %q", apis[0])
	}
}

func TestWriter_StopsAfterAFailedWrite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w := NewWriter(root, workDir)

	err := w.Record(userText("hi"), nil)
	if err == nil || !strings.HasPrefix(err.Error(), "session: ") {
		t.Fatalf("err = %v, want a session error", err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if again := w.Record(userText("again"), nil); again == nil || again.Error() != err.Error() {
		t.Errorf("second record err = %v, want the first error again", again)
	}
	if _, statErr := os.Stat(root); !os.IsNotExist(statErr) {
		t.Error("expected nothing written after the first failure")
	}

	w.Rotate()
	if err := w.Record(userText("new session"), nil); err != nil {
		t.Errorf("after rotate: %v", err)
	}
	w.Close()
	if files := sessionFiles(t, root); len(files) != 1 {
		t.Errorf("got %d files after rotate, want 1", len(files))
	}
}

func TestProjectKey(t *testing.T) {
	cases := map[string]string{
		"/home/someone/project": "-home-someone-project",
		"/home/someone/my repo": "-home-someone-my repo",
		`C:\Users\someone\repo`: "C--Users-someone-repo",
	}
	for in, want := range cases {
		if got := projectKey(in); got != want {
			t.Errorf("projectKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriter_SavedFollowsTheFile(t *testing.T) {
	root := t.TempDir()
	w := NewWriter(root, workDir)
	if w.Saved() {
		t.Error("saved before the first message")
	}
	if err := w.Record(userText("hi"), nil); err != nil {
		t.Fatal(err)
	}
	first := w.ID()
	if !w.Saved() {
		t.Error("not saved after the first message")
	}
	w.Rotate()
	if w.Saved() || w.ID() == first {
		t.Errorf("after rotate: saved=%v id=%s, want a new unsaved id", w.Saved(), w.ID())
	}
	tr, err := Load(filepath.Join(w.Dir(), first+fileExt))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Continue(tr); err != nil {
		t.Fatal(err)
	}
	if !w.Saved() || w.ID() != first {
		t.Errorf("after continue: saved=%v id=%s, want %s", w.Saved(), w.ID(), first)
	}
	w.Close()
}
