package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type menuOption struct {
	key   string
	label string
}

type menuAction int

const (
	menuIdle menuAction = iota
	menuChosen
	menuCancelled
)

type menu struct {
	title   string
	options []menuOption
	cursor  int
}

var (
	menuTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(colorPending)
	menuCursorStyle = lipgloss.NewStyle().Bold(true).Foreground(colorUser)
	menuKeyStyle    = lipgloss.NewStyle().Foreground(colorMuted)
)

func newMenu(title string, options ...menuOption) *menu {
	return &menu{title: title, options: options}
}

func (m *menu) selected() menuOption {
	return m.options[m.cursor]
}

func (m *menu) update(msg tea.KeyMsg) menuAction {
	switch key := msg.String(); key {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.options)-1 {
			m.cursor++
		}
	case "enter":
		return menuChosen
	case "esc":
		return menuCancelled
	default:
		for i, o := range m.options {
			if o.key != "" && strings.EqualFold(o.key, key) {
				m.cursor = i
				return menuChosen
			}
		}
	}
	return menuIdle
}

func (m *menu) height() int {
	if m == nil {
		return 0
	}
	h := len(m.options)
	if m.title != "" {
		h++
	}
	return h
}

func (m *menu) view(width int) string {
	var lines []string
	if m.title != "" {
		lines = append(lines, menuTitleStyle.Render(m.title))
	}
	for i, o := range m.options {
		cursor, label := "  ", o.label
		if i == m.cursor {
			cursor = menuCursorStyle.Render("› ")
			label = menuCursorStyle.Render(label)
		}
		key := "  "
		if o.key != "" {
			key = menuKeyStyle.Render(o.key + " ")
		}
		lines = append(lines, cursor+key+label)
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "…")
	}
	return strings.Join(lines, "\n")
}
