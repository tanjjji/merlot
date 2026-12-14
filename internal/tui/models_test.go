package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/tool"
)

type fakeSwitcher struct {
	entries []ModelEntry
	calls   []string
	reset   bool
	err     error
}

func (f *fakeSwitcher) Models() []ModelEntry { return f.entries }

func (f *fakeSwitcher) Use(provider, model string) (bool, error) {
	f.calls = append(f.calls, provider+"/"+model)
	if f.err != nil {
		return false, f.err
	}
	for i := range f.entries {
		e := &f.entries[i]
		e.Active = e.Provider == provider && e.Model == model
	}
	return f.reset, nil
}

func newSwitcherModel(t *testing.T) (*Model, *fakeSwitcher) {
	t.Helper()
	sw := &fakeSwitcher{entries: []ModelEntry{
		{Provider: "anthropic", Model: "claude-opus-5-5", API: "anthropic", Active: true},
		{Provider: "ollama", Model: "qwen3-coder", API: "openai"},
		{Provider: "openrouter", Model: "qwen/qwen3-coder", API: "openai", MissingKey: true},
	}}
	m := NewModel(agent.New(nil, tool.NewRegistry()), sw)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return updated.(*Model), sw
}

func typeAndEnter(t *testing.T, m *Model, text string) *Model {
	t.Helper()
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	m = updated.(*Model)
	return press(t, m, tea.KeyEnter)
}

func press(t *testing.T, m *Model, k tea.KeyType) *Model {
	t.Helper()
	updated, _ := m.Update(tea.KeyMsg{Type: k})
	return updated.(*Model)
}

func lastEntry(m *Model) *logEntry { return m.log[len(m.log)-1] }

func TestCommand_ModelOpensPickerOnActiveEntry(t *testing.T) {
	m, _ := newSwitcherModel(t)
	m = typeAndEnter(t, m, "/model")

	if m.picker == nil {
		t.Fatal("expected the picker to open")
	}
	if m.picker.cursor != 0 {
		t.Errorf("cursor = %d, want the active entry", m.picker.cursor)
	}
	if m.processing {
		t.Error("a command must not start a turn")
	}
	if m.acceptingInput() {
		t.Error("expected input to be blocked while the picker is open")
	}
}

func TestPicker_NavigateAndSelect(t *testing.T) {
	m, sw := newSwitcherModel(t)
	m = typeAndEnter(t, m, "/model")
	m = press(t, m, tea.KeyDown)
	m = press(t, m, tea.KeyDown)
	m = press(t, m, tea.KeyDown)
	m = press(t, m, tea.KeyUp)
	m = press(t, m, tea.KeyEnter)

	if m.picker != nil {
		t.Error("expected the picker to close")
	}
	if len(sw.calls) != 1 || sw.calls[0] != "ollama/qwen3-coder" {
		t.Errorf("calls = %v", sw.calls)
	}
	if got := modelLabel(m.active.Model, m.active.Provider); got != "qwen3-coder — ollama" {
		t.Errorf("active model = %q", got)
	}
	if e := lastEntry(m); e.kind != entrySystem || !strings.Contains(e.text, "qwen3-coder — ollama") {
		t.Errorf("last entry = %+v", e)
	}
}

func TestPicker_EscCancels(t *testing.T) {
	m, sw := newSwitcherModel(t)
	m = typeAndEnter(t, m, "/model")
	m = press(t, m, tea.KeyDown)
	m = press(t, m, tea.KeyEsc)

	if m.picker != nil || len(sw.calls) != 0 {
		t.Errorf("picker=%v calls=%v", m.picker, sw.calls)
	}
}

func TestPicker_RendersWithinBounds(t *testing.T) {
	m, _ := newSwitcherModel(t)
	m = typeAndEnter(t, m, "/model")
	out := m.renderPicker(30, 4)
	lines := strings.Split(out, "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 30 {
			t.Errorf("line %q is %d wide", l, w)
		}
	}

	view := m.View()
	if !strings.Contains(view, "key not set") {
		t.Error("expected entries missing their key to be marked")
	}
	if got := strings.Count(view, "\n") + 1; got != 24 {
		t.Errorf("view has %d lines, want 24", got)
	}
}

func TestCommand_ModelDirect(t *testing.T) {
	m, sw := newSwitcherModel(t)
	sw.reset = true
	m = typeAndEnter(t, m, "/model openrouter/qwen/qwen3-coder")

	if len(sw.calls) != 1 || sw.calls[0] != "openrouter/qwen/qwen3-coder" {
		t.Errorf("calls = %v", sw.calls)
	}
	if e := lastEntry(m); !strings.Contains(e.text, "conversation reset") {
		t.Errorf("expected a reset notice, got %q", e.text)
	}
}

func TestCommand_ErrorsAreShown(t *testing.T) {
	cases := map[string]string{
		"/model nope":      "usage",
		"/model a b":       "usage",
		"/foo":             "unknown command",
		"/model ollama/x?": "boom",
	}
	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			m, sw := newSwitcherModel(t)
			sw.err = errors.New("boom")
			m = typeAndEnter(t, m, input)
			e := lastEntry(m)
			if e.kind != entryError || !strings.Contains(e.text, want) {
				t.Errorf("last entry = %+v, want error containing %q", e, want)
			}
		})
	}
}

func TestCommand_IgnoredWhileProcessing(t *testing.T) {
	m, _ := newSwitcherModel(t)
	m.processing = true
	m = typeAndEnter(t, m, "/model")
	if m.picker != nil {
		t.Error("expected /model to be ignored during a turn")
	}
}

func TestCommand_WithoutSwitcher(t *testing.T) {
	m := newTestModel(t)
	m = typeAndEnter(t, m, "/model")
	if e := lastEntry(m); e.kind != entryError {
		t.Errorf("last entry = %+v", e)
	}
}
