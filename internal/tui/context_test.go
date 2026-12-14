package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/tool"
)

func newContextModel(t *testing.T) *Model {
	t.Helper()
	tools := tool.NewRegistry()
	tools.Register(&tool.BashTool{WorkDir: t.TempDir()})
	a := agent.New(nil, tools)

	var longResult []string
	for i := 1; i <= 30; i++ {
		longResult = append(longResult, fmt.Sprintf("line %d", i))
	}
	a.History = []message.Message{
		{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "list " + strings.Repeat("files ", 40)}}},
		{Role: message.RoleAssistant, Content: []message.ContentBlock{
			message.TextBlock{Text: "Sure."},
			message.ToolCallBlock{ID: "call_1", Name: "Bash", Input: json.RawMessage(`{"command":"ls ` + strings.Repeat("x", 150) + `"}`), Signature: "sig"},
		}},
		{Role: message.RoleUser, Content: []message.ContentBlock{
			message.ToolResultBlock{ToolCallID: "call_1", Name: "Bash", Content: strings.Join(longResult, "\n"), IsError: true},
		}},
	}

	m := NewModel(a, nil)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return updated.(*Model)
}

func contextText(m *Model) string {
	return ansi.Strip(m.renderContext(m.inspector.snapshot, m.inspector.viewport.Width))
}

func TestContext_OpensAndClosesWithEsc(t *testing.T) {
	m := newTestModel(t)
	m = typeAndEnter(t, m, "/context")

	if m.inspector == nil {
		t.Fatal("expected /context to open the context view")
	}
	if m.acceptingInput() {
		t.Error("expected input to be blocked while the context view is open")
	}
	out := contextText(m)
	for _, want := range []string{"System prompt", "You are a coding assistant", "Instructions (0)", "Skills (0)", "none loaded", "Tools (0)", "Messages (0)", "no messages yet", "none reported"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in the context view", want)
		}
	}

	m = press(t, m, tea.KeyEsc)
	if m.inspector != nil {
		t.Error("expected Esc to close the context view")
	}
}

func TestContext_ShowsEveryBlockInFull(t *testing.T) {
	m := newContextModel(t)
	m = typeAndEnter(t, m, "/context")
	out := contextText(m)

	for _, want := range []string{
		"Tools (1)", "Bash", `"command"`,
		"Messages (3)", "#1 user", "#2 assistant", "#3 user",
		"Sure.", "tool_call Bash", "id call_1", "signature 3 B",
		"tool_result Bash", "error", "line 1", "line 30",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in the context view", want)
		}
	}
}

func TestContext_ListsTheInstructionFiles(t *testing.T) {
	m := newContextModel(t)
	m.agent.Instructions = []agent.Instruction{
		{Path: "AGENTS.md", Content: "always run the tests"},
		{Path: "CLAUDE.md", Content: strings.Repeat("x", 1500), Truncated: true},
	}
	m = typeAndEnter(t, m, "/context")
	out := contextText(m)

	for _, want := range []string{
		"Instructions (2)",
		"AGENTS.md · 20 chars",
		"CLAUDE.md · 1,500 chars · truncated",
		`<instructions path="AGENTS.md">`,
		"always run the tests",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in the context view", want)
		}
	}
	if !regexp.MustCompile(`Instructions\s+2\s+1,520\s`).MatchString(out) {
		t.Errorf("expected an Instructions row with 2 items and 1,520 chars")
	}
}

func TestContext_ListsTheSkills(t *testing.T) {
	m := newContextModel(t)
	m.agent.Skills = []agent.Skill{
		{Name: "pdf", Description: "Work with PDF files.", Scope: "project", Path: "/skills/pdf/SKILL.md"},
		{Name: "review", Description: "Review a diff.", Scope: "global", Path: "/skills/review/SKILL.md"},
	}
	m = typeAndEnter(t, m, "/context")
	out := contextText(m)

	for _, want := range []string{
		"Skills (2)",
		"pdf · project · /skills/pdf/SKILL.md",
		"review · global · /skills/review/SKILL.md",
		"Review a diff.",
		"- pdf: Work with PDF files.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in the context view", want)
		}
	}
	if !regexp.MustCompile(`Skills\s+2\s+43\s`).MatchString(out) {
		t.Errorf("expected a Skills row with 2 items and 43 chars")
	}
}

func TestWarn_ShowsAWarningEntry(t *testing.T) {
	m := newTestModel(t)
	m.Warn("project instructions: skipped CLAUDE.md: permission denied")

	e := lastEntry(m)
	if e.kind != entryWarning {
		t.Errorf("kind = %v, want entryWarning", e.kind)
	}
	if out := ansi.Strip(m.renderEntry(e, 80)); !strings.Contains(out, "! project instructions: skipped CLAUDE.md") {
		t.Errorf("rendered warning = %q", out)
	}
}

func TestContext_FitsTheScreen(t *testing.T) {
	for _, w := range []int{12, 30, 80} {
		m := newContextModel(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m = typeAndEnter(t, m, "/context")

		view := m.View()
		if n := strings.Count(view, "\n") + 1; n != 24 {
			t.Errorf("width %d: view has %d lines, want 24", w, n)
		}
		for i, l := range strings.Split(m.renderContext(m.inspector.snapshot, w)+"\n"+view, "\n") {
			if sw := ansi.StringWidth(l); sw > w {
				t.Errorf("width %d: line %d is %d cells wide: %q", w, i, sw, ansi.Strip(l))
			}
		}
	}
}

func TestContext_ResizeRewrapsTheView(t *testing.T) {
	m := newContextModel(t)
	m = typeAndEnter(t, m, "/context")
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 20})

	if m.inspector.viewport.Width != 40 || m.inspector.viewport.Height != m.viewport.Height {
		t.Errorf("context viewport is %dx%d", m.inspector.viewport.Width, m.inspector.viewport.Height)
	}
	if n := strings.Count(m.View(), "\n") + 1; n != 20 {
		t.Errorf("view has %d lines, want 20", n)
	}
}

func TestContext_ScrollKeysMoveTheContextView(t *testing.T) {
	m := newContextModel(t)
	m = typeAndEnter(t, m, "/context")
	mainOffset := m.viewport.YOffset

	m = press(t, m, tea.KeyPgDown)
	if m.inspector.viewport.YOffset == 0 {
		t.Error("expected PgDown to scroll the context view")
	}
	if m.viewport.YOffset != mainOffset {
		t.Error("expected the conversation to stay put")
	}
	m = press(t, m, tea.KeyHome)
	if m.inspector.viewport.YOffset != 0 {
		t.Error("expected Home to go back to the top")
	}
}

func TestContext_IgnoredWhileProcessing(t *testing.T) {
	m := newTestModel(t)
	m.processing = true
	m = typeAndEnter(t, m, "/context")
	if m.inspector != nil {
		t.Error("expected /context to be ignored during a turn")
	}
}

func TestContext_SaveWritesToTheGivenPath(t *testing.T) {
	m := newContextModel(t)
	path := filepath.Join(t.TempDir(), "ctx.json")
	m = typeAndEnter(t, m, "/context save "+path)

	if e := lastEntry(m); e.kind != entrySystem || !strings.Contains(e.text, path) {
		t.Errorf("last entry = %+v", e)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading saved context: %v", err)
	}
	if !json.Valid(raw) || !strings.Contains(string(raw), `"tool_call_id": "call_1"`) {
		t.Errorf("unexpected file contents:\n%s", raw)
	}
}

func TestContext_SaveDefaultsToATimestampedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	m := newTestModel(t)
	m = typeAndEnter(t, m, "/context save")

	matches, _ := filepath.Glob(filepath.Join(dir, "merlot-context-*.json"))
	if len(matches) != 1 {
		t.Fatalf("expected one saved file, found %v", matches)
	}
	if e := lastEntry(m); !strings.Contains(e.text, matches[0]) {
		t.Errorf("expected the notice to name %s, got %q", matches[0], e.text)
	}
}

func TestContext_CommandErrors(t *testing.T) {
	cases := map[string]string{
		"/context dump":                         "usage",
		"/context save /nonexistent/dir/a.json": "no such file",
	}
	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			m := newTestModel(t)
			m = typeAndEnter(t, m, input)
			if e := lastEntry(m); e.kind != entryError || !strings.Contains(e.text, want) {
				t.Errorf("last entry = %+v, want error containing %q", e, want)
			}
		})
	}
}

func TestFooter_ShowsModelAndSessionUsage(t *testing.T) {
	m, _ := newSwitcherModel(t)
	if strings.Contains(m.View(), " in ") {
		t.Error("expected no usage in the footer before any request")
	}

	m.Update(usageMsg{session: agent.Usage{InputTokens: 12_345, OutputTokens: 1_050}})
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	footer := strings.Join(lines[len(lines)-3:], "\n")

	if !strings.Contains(footer, "ready  ·  claude-opus-5-5  ·  in 12.3k / out 1.1k") {
		t.Errorf("unexpected status line in:\n%s", footer)
	}
	if strings.Contains(footer, "claude-opus-5-5 — anthropic") {
		t.Error("expected the provider to be left out of the footer")
	}
}

func TestCompactCount(t *testing.T) {
	cases := map[int]string{0: "0", 999: "999", 1000: "1k", 12_345: "12.3k", 999_949: "999.9k", 999_950: "1M", 2_500_000: "2.5M"}
	for n, want := range cases {
		if got := compactCount(n); got != want {
			t.Errorf("compactCount(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestGroupDigits(t *testing.T) {
	cases := map[int]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234"}
	for n, want := range cases {
		if got := groupDigits(n); got != want {
			t.Errorf("groupDigits(%d) = %q, want %q", n, got, want)
		}
	}
}
