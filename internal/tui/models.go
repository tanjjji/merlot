package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type ModelEntry struct {
	Provider   string
	Model      string
	API        string
	Active     bool
	MissingKey bool
}

type ModelSwitcher interface {
	Models() []ModelEntry
	Use(provider, model string) (reset bool, err error)
}

type modelPicker struct {
	entries []ModelEntry
	cursor  int
}

var (
	pickerTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(colorAgent)
	pickerCursorStyle = lipgloss.NewStyle().Bold(true).Foreground(colorUser)
	pickerActiveStyle = lipgloss.NewStyle().Foreground(colorOK)
	pickerMutedStyle  = lipgloss.NewStyle().Foreground(colorMuted)
	pickerWarnStyle   = lipgloss.NewStyle().Foreground(colorPending)
)

func modelLabel(model, provider string) string {
	return model + " — " + provider
}

func (m *Model) refreshActiveModel() {
	m.active = ModelEntry{}
	if m.switcher == nil {
		return
	}
	for _, e := range m.switcher.Models() {
		if e.Active {
			m.active = e
			return
		}
	}
}

func (m *Model) runCommand(input string) {
	fields := strings.Fields(input)
	switch fields[0] {
	case "/model":
		if m.switcher == nil {
			m.addEntry(&logEntry{kind: entryError, text: "model switching is not available"})
			return
		}
		switch len(fields) {
		case 1:
			m.openPicker()
		case 2:
			provider, model, ok := strings.Cut(fields[1], "/")
			if !ok || provider == "" || model == "" {
				m.addEntry(&logEntry{kind: entryError, text: "usage: /model [provider/model]"})
				return
			}
			m.switchModel(provider, model)
		default:
			m.addEntry(&logEntry{kind: entryError, text: "usage: /model [provider/model]"})
		}
	case "/context":
		m.runContextCommand(strings.TrimSpace(strings.TrimPrefix(input, "/context")))
	case "/resume":
		m.runResumeCommand(fields[1:])
	case "/new":
		m.runNewCommand(fields[1:])
	default:
		m.addEntry(&logEntry{kind: entryError, text: fmt.Sprintf("unknown command %s", fields[0])})
	}
}

func (m *Model) openPicker() {
	entries := m.switcher.Models()
	if len(entries) == 0 {
		m.addEntry(&logEntry{kind: entryError, text: "no models configured"})
		return
	}
	p := &modelPicker{entries: entries}
	for i, e := range entries {
		if e.Active {
			p.cursor = i
		}
	}
	m.picker = p
}

func (m *Model) switchModel(provider, model string) {
	reset, err := m.switcher.Use(provider, model)
	if err != nil {
		m.addEntry(&logEntry{kind: entryError, text: err.Error()})
		return
	}
	m.refreshActiveModel()
	m.refreshSession()
	text := "using " + modelLabel(model, provider)
	if reset {
		text += " · conversation reset (different api)"
	}
	m.addEntry(&logEntry{kind: entrySystem, text: text})
}

func (m *Model) handlePickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.picker
	switch msg.String() {
	case "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "down":
		if p.cursor < len(p.entries)-1 {
			p.cursor++
		}
	case "esc":
		m.picker = nil
	case "enter":
		e := p.entries[p.cursor]
		m.picker = nil
		m.switchModel(e.Provider, e.Model)
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) renderPicker(width, height int) string {
	p := m.picker
	lines := []string{pickerTitleStyle.Render("Select a model"), ""}

	first, last := pickerWindow(p.cursor, len(p.entries), max(height-len(lines), 1))

	for i := first; i < last; i++ {
		e := p.entries[i]
		cursor := "  "
		if i == p.cursor {
			cursor = pickerCursorStyle.Render("› ")
		}
		dot := "  "
		if e.Active {
			dot = pickerActiveStyle.Render("● ")
		}
		label := modelLabel(e.Model, e.Provider)
		if i == p.cursor {
			label = pickerCursorStyle.Render(label)
		}
		line := cursor + dot + label + pickerMutedStyle.Render(" ("+e.API+")")
		if e.MissingKey {
			line += pickerWarnStyle.Render(" · key not set")
		}
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines[:height], "\n")
}
