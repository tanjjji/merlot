package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func testMenu() *menu {
	return newMenu("Pick", menuOption{key: "y", label: "Yes"}, menuOption{key: "a", label: "Always"}, menuOption{label: "Nope"})
}

func TestMenu_ArrowsMoveAndStayInRange(t *testing.T) {
	m := testMenu()
	m.update(keyMsg("up"))
	if m.cursor != 0 {
		t.Errorf("cursor = %d, want 0", m.cursor)
	}
	for range 5 {
		m.update(keyMsg("down"))
	}
	if m.cursor != 2 {
		t.Errorf("cursor = %d, want 2", m.cursor)
	}
}

func TestMenu_EnterChoosesTheHighlightedOption(t *testing.T) {
	m := testMenu()
	m.update(keyMsg("down"))
	if got := m.update(keyMsg("enter")); got != menuChosen {
		t.Fatalf("action = %v, want menuChosen", got)
	}
	if m.selected().label != "Always" {
		t.Errorf("selected %q, want Always", m.selected().label)
	}
}

func TestMenu_ShortcutChoosesImmediately(t *testing.T) {
	m := testMenu()
	if got := m.update(keyMsg("A")); got != menuChosen || m.selected().key != "a" {
		t.Errorf("action = %v, selected %+v", got, m.selected())
	}
}

func TestMenu_EscCancelsAndUnknownKeysAreIgnored(t *testing.T) {
	m := testMenu()
	if got := m.update(keyMsg("z")); got != menuIdle {
		t.Errorf("unknown key action = %v, want menuIdle", got)
	}
	if got := m.update(keyMsg("esc")); got != menuCancelled {
		t.Errorf("esc action = %v, want menuCancelled", got)
	}
}

func TestMenu_ViewHeightMatchesAndFitsWidth(t *testing.T) {
	m := testMenu()
	for _, w := range []int{4, 10, 40} {
		lines := strings.Split(m.view(w), "\n")
		if len(lines) != m.height() {
			t.Errorf("width %d: %d lines, height() = %d", w, len(lines), m.height())
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > w {
				t.Errorf("width %d: line %q is %d wide", w, l, ansi.StringWidth(l))
			}
		}
	}
	var nilMenu *menu
	if nilMenu.height() != 0 {
		t.Error("a nil menu has no height")
	}
}
