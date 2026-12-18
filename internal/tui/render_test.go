package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/tool"
)

// fillWithLongContent adds one of every entry kind, each with content that
// is wider than any terminal: long words, URLs, code lines, tables.
func fillWithLongContent(m *Model) {
	m.addEntry(&logEntry{kind: entryUser, text: strings.Repeat("palavra ", 30) + "https://example.com/" + strings.Repeat("x", 150)})
	m.Update(assistantTextMsg{text: "## Um título bem comprido que não cabe numa linha estreita\n\n" +
		"Texto **negrito** " + strings.Repeat("longo ", 40) + "\n\n" +
		"- item " + strings.Repeat("abc ", 30) + "\n\n" +
		"> citação " + strings.Repeat("q ", 50) + "\n\n" +
		"| coluna a | coluna b |\n|---|---|\n| " + strings.Repeat("v ", 30) + " | b |\n\n" +
		"```\n" + strings.Repeat("code", 50) + "\n```\n\n" +
		"url: " + strings.Repeat("y", 200)})
	m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"echo ` + strings.Repeat("z", 200) + `"}`)})
	m.Update(toolCallFinishedMsg{name: "Bash", result: tool.Result{Content: strings.Repeat("w", 300) + "\n" + strings.Repeat("a b ", 80)}})
	m.Update(toolCallStartedMsg{name: "Bash", input: []byte(`{"command":"x"}`)})
	m.Update(permissionRequestMsg{toolName: "Bash", respond: make(chan agent.Decision, 1)})
	m.addEntry(&logEntry{kind: entryError, text: "google: api error: " + strings.Repeat("e", 200)})
	m.textInput.SetValue(strings.Repeat("digitando ", 30))
}

func TestRender_NoLineExceedsTerminalWidth(t *testing.T) {
	for _, w := range []int{12, 30, 50, 80, 120} {
		m := newTestModel(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		fillWithLongContent(m)

		for name, out := range map[string]string{"log": m.renderLog(), "view": m.View()} {
			for i, l := range strings.Split(out, "\n") {
				if sw := ansi.StringWidth(l); sw > w {
					t.Errorf("width %d: %s line %d is %d cells wide: %q", w, name, i, sw, ansi.Strip(l))
				}
			}
		}
	}
}

func TestRender_ViewFillsExactlyTheScreenHeight(t *testing.T) {
	for _, w := range []int{12, 30, 80} {
		m := newTestModel(t)
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		fillWithLongContent(m)
		m.viewport.GotoTop()

		if n := strings.Count(m.View(), "\n") + 1; n != 24 {
			t.Errorf("width %d: view has %d lines, want 24", w, n)
		}
	}
}

func TestRender_ResizeRewrapsExistingContent(t *testing.T) {
	m := newTestModel(t)
	m.Update(assistantTextMsg{text: strings.Repeat("palavra ", 40)})

	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	for i, l := range strings.Split(m.renderLog(), "\n") {
		if sw := ansi.StringWidth(l); sw > 40 {
			t.Errorf("after shrinking, line %d is %d cells wide", i, sw)
		}
	}
}
