package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/skills"
	"github.com/tanjjji/merlot/internal/tool"
)

func setupAgent(t *testing.T) *agent.Agent {
	t.Helper()
	found := []skills.Skill{
		{Name: "grilling", Scope: "project"},
		{Name: "prototype", Scope: "project"},
		{Name: "simplify", Scope: "global"},
		{Name: "code-review", Scope: "global"},
		{Name: "dataviz", Scope: "global"},
	}
	tools := tool.NewRegistry()
	tools.Register(&tool.BashTool{WorkDir: t.TempDir()})
	tools.Register(tool.NewSkillTool(found))
	a := agent.New(nil, tools)
	a.Instructions = []agent.Instruction{{Path: "AGENTS.md", Content: "rules"}}
	a.Skills = found
	a.Setup = agent.Setup{
		Tools:        []agent.Check{{Name: "Bash", Loaded: true}, {Name: "Skill", Loaded: true}},
		Instructions: []agent.Check{{Name: "AGENTS.md", Loaded: true}, {Name: "CLAUDE.md", Off: true}},
		Skills: []agent.Check{
			{Name: "project", Loaded: true, Items: []string{"grilling", "prototype"}},
			{Name: "global", Loaded: true, Items: []string{"simplify", "code-review", "dataviz"}},
		},
	}
	return a
}

func sizedModel(a *agent.Agent, width, height int) *Model {
	sw := &fakeSwitcher{entries: []ModelEntry{{Provider: "env", Model: "claude-opus-5-5", API: "anthropic", Active: true}}}
	m := NewModel(a, sw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return updated.(*Model)
}

func headerText(m *Model) []string {
	lines := strings.Split(ansi.Strip(m.header), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return lines
}

func TestHeader_ShowsTheStartingContext(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	h := headerText(m)

	if h[0] != " "+headerTitle {
		t.Errorf("title = %q", h[0])
	}
	if !strings.HasPrefix(h[1], " model: claude-opus-5-5 · context size: ~") || !strings.HasSuffix(h[1], " tokens · 0 messages") {
		t.Errorf("model line = %q", h[1])
	}
	want := []string{
		" Starting context:",
		"   system prompt ✓    context files:         skills:",
		"   tools:               - AGENTS.md ✓          project ✓ grilling, prototype",
		"     Bash  ✓            - CLAUDE.md ✗ off      global  ✓ simplify, code-review, dataviz",
		"     Skill ✓",
	}
	if got := h[2 : len(h)-1]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("starting context =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Trim(h[len(h)-1], "─") != "" {
		t.Errorf("expected a rule under the header, got %q", h[len(h)-1])
	}
}

func TestHeader_LeavesTheProviderOut(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	if h := headerText(m); strings.Contains(h[1], "env") {
		t.Errorf("model line = %q, want only the model name", h[1])
	}
}

func TestHeader_MarksWhatSettingsLeftOut(t *testing.T) {
	a := agent.New(nil, tool.NewRegistry())
	a.Instructions = []agent.Instruction{{Path: "CLAUDE.md", Content: "x", Truncated: true}}
	a.Setup = agent.Setup{
		Tools:        []agent.Check{{Name: "Bash", Loaded: true}, {Name: "Skill", Off: true}},
		Instructions: []agent.Check{{Name: "CLAUDE.md", Loaded: true}, {Name: "GEMINI.md", Off: true}},
		Skills:       []agent.Check{{Name: "global", Off: true, Items: []string{"deploy", "review"}}},
	}
	text := strings.Join(headerText(sizedModel(a, 120, 30)), "\n")

	for _, want := range []string{"Skill ✗ off", "- CLAUDE.md ✓ truncated", "- GEMINI.md ✗ off", "global ✗ off (deploy, review)"} {
		if !strings.Contains(text, want) {
			t.Errorf("header is missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "project") {
		t.Errorf("a scope with no skills should not be listed:\n%s", text)
	}
}

func TestHeader_HidesGroupsWithNothingFound(t *testing.T) {
	a := agent.New(nil, tool.NewRegistry())
	a.Setup = agent.Setup{Tools: []agent.Check{{Name: "Bash", Loaded: true}}}
	h := headerText(sizedModel(a, 120, 30))
	if got := h[3]; got != "   system prompt ✓" {
		t.Errorf("groups line = %q", got)
	}
	text := strings.Join(h, "\n")
	if !strings.Contains(text, "Bash ✓") || strings.Contains(text, "Skill") {
		t.Errorf("expected only Bash under tools:\n%s", text)
	}
	if strings.Contains(text, "context files") || strings.Contains(text, "skills") {
		t.Errorf("groups with nothing found should be hidden:\n%s", text)
	}

	a.Setup.Instructions = []agent.Check{{Name: "CLAUDE.md", Off: true}}
	text = strings.Join(headerText(sizedModel(a, 120, 30)), "\n")
	if !strings.Contains(text, "context files:") || !strings.Contains(text, "- CLAUDE.md ✗ off") || strings.Contains(text, "skills") {
		t.Errorf("a file left out by the settings should be listed, skills still hidden:\n%s", text)
	}

	a.Setup.Instructions = nil
	a.Setup.Skills = []agent.Check{{Name: "global", Off: true, Items: []string{"pdf"}}}
	text = strings.Join(headerText(sizedModel(a, 120, 30)), "\n")
	if strings.Contains(text, "context files") || !strings.Contains(text, "global ✗ off (pdf)") {
		t.Errorf("skills left out should be listed, context files hidden:\n%s", text)
	}

	h = headerText(newTestModel(t))
	if !strings.HasPrefix(h[1], " model: ✗ · ") {
		t.Errorf("model line = %q, want an ✗ for the missing model", h[1])
	}
	if !strings.Contains(strings.Join(h, "\n"), "tools: ✗") {
		t.Errorf("expected an ✗ for a session without tools:\n%s", strings.Join(h, "\n"))
	}
}

func TestHeader_ListsAsManySkillsAsFit(t *testing.T) {
	h := headerText(sizedModel(setupAgent(t), 70, 30))
	text := strings.Join(h, "\n")
	for _, want := range []string{"project ✓ grilling +1", "global  ✓ simplify +2"} {
		if !strings.Contains(text, want) {
			t.Errorf("header is missing %q:\n%s", want, text)
		}
	}

	a := setupAgent(t)
	a.Setup.Skills[1] = agent.Check{Name: "global", Off: true, Items: []string{"simplify", "code-review", "dataviz"}}
	for width, want := range map[int]string{120: "global  ✗ off (simplify, code-review, dataviz)", 70: "global  ✗ off (3)"} {
		if text := strings.Join(headerText(sizedModel(a, width, 30)), "\n"); !strings.Contains(text, want) {
			t.Errorf("width %d: header is missing %q:\n%s", width, want, text)
		}
	}
}

func TestHeader_StacksSkillsBelowWhenNarrow(t *testing.T) {
	h := headerText(sizedModel(setupAgent(t), 45, 30))
	want := []string{
		"   skills:",
		"     project ✓ grilling, prototype",
		"     global  ✓ simplify, code-review, dataviz",
	}
	if got := h[len(h)-4 : len(h)-1]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("skills =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestHeader_StacksEverythingWhenColumnsDoNotFit(t *testing.T) {
	h := headerText(sizedModel(setupAgent(t), 40, 40))
	var starts []string
	for _, l := range h {
		if trimmed := strings.TrimSpace(l); strings.HasSuffix(trimmed, ":") || strings.HasPrefix(trimmed, "system prompt") {
			starts = append(starts, trimmed)
		}
	}
	want := "Starting context:|system prompt ✓|tools:|context files:|skills:"
	if got := strings.Join(starts, "|"); got != want {
		t.Errorf("groups = %s, want %s", got, want)
	}
}

func TestHeader_FitsAnyScreen(t *testing.T) {
	for _, size := range [][2]int{{12, 24}, {30, 24}, {45, 30}, {75, 20}, {120, 24}, {120, 8}, {80, 4}} {
		w, h := size[0], size[1]
		m := sizedModel(setupAgent(t), w, h)
		view := m.View()
		if n := strings.Count(view, "\n") + 1; n != h {
			t.Errorf("%dx%d: view has %d lines", w, h, n)
		}
		for i, l := range strings.Split(view, "\n") {
			if sw := ansi.StringWidth(l); sw > w {
				t.Errorf("%dx%d: line %d is %d cells wide: %q", w, h, i, sw, ansi.Strip(l))
			}
		}
		if m.viewport.Height < 1 {
			t.Errorf("%dx%d: viewport height %d", w, h, m.viewport.Height)
		}
	}
}

func TestHeader_ResizeRecomputesTheViewportHeight(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	wide := m.viewport.Height
	m.Update(tea.WindowSizeMsg{Width: 45, Height: 30})

	if got := len(headerText(m)); m.viewport.Height != 30-got-footerLines {
		t.Errorf("viewport height %d with a %d-line header", m.viewport.Height, got)
	}
	if m.viewport.Height >= wide {
		t.Errorf("expected the stacked header to leave less room: %d -> %d", wide, m.viewport.Height)
	}
}

func TestHeader_StaysOnTopWhileScrolling(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	fillLog(m, 100)
	before := strings.Join(strings.Split(m.View(), "\n")[:len(headerText(m))], "\n")

	for _, key := range []tea.KeyType{tea.KeyPgUp, tea.KeyCtrlHome} {
		updated, _ := m.Update(tea.KeyMsg{Type: key})
		m = updated.(*Model)
		view := strings.Split(m.View(), "\n")
		if got := strings.Join(view[:len(headerText(m))], "\n"); got != before {
			t.Errorf("after %v the header moved:\n%s", key, ansi.Strip(got))
		}
		if len(view) != 30 {
			t.Errorf("after %v the view has %d lines, want 30", key, len(view))
		}
	}
}

func TestHeader_UpdatesWhenTheTurnEnds(t *testing.T) {
	m := sizedModel(setupAgent(t), 120, 30)
	m.agent.History = []message.Message{
		{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "hi"}}},
	}
	if h := headerText(m); !strings.HasSuffix(h[1], " · 0 messages") {
		t.Errorf("expected the header to keep its last state mid-turn, got %q", h[1])
	}

	updated, _ := m.Update(turnDoneMsg{})
	m = updated.(*Model)
	if h := headerText(m); !strings.HasSuffix(h[1], " · 1 message") {
		t.Errorf("expected the header to refresh when the turn ends, got %q", h[1])
	}
}

func TestHeader_FollowsAModelSwitch(t *testing.T) {
	m, _ := newSwitcherModel(t)
	m.switchModel("ollama", "qwen3-coder")

	if h := headerText(m); !strings.Contains(h[1], "model: qwen3-coder ·") {
		t.Errorf("expected the header to show the new model, got %q", h[1])
	}
}

func TestHeader_ShowsOnEveryScreen(t *testing.T) {
	m, _ := newSwitcherModel(t)
	for _, cmd := range []string{"/context", "/model"} {
		m.inspector, m.picker = nil, nil
		m = typeAndEnter(t, m, cmd)
		view := strings.Split(ansi.Strip(m.View()), "\n")
		if !strings.Contains(view[0], "Merlot Harness") || !strings.Contains(view[1], "model: claude-opus-5-5") {
			t.Errorf("%s: expected the header on top, got %q", cmd, view[:2])
		}
		if len(view) != 24 {
			t.Errorf("%s: view has %d lines, want 24", cmd, len(view))
		}
	}
}

func TestHeaderNames(t *testing.T) {
	names := make([]string, 12)
	for i := range names {
		names[i] = fmt.Sprintf("skill-%d", i)
	}
	cases := map[int]string{
		200: strings.Join(names, ", "),
		28:  "skill-0, skill-1, skill-2 +9",
		10:  "12",
	}
	for room, want := range cases {
		if got := ansi.Strip(headerNames(names, room, commandStyle)); got != want {
			t.Errorf("room %d: got %q, want %q", room, got, want)
		}
	}
}
