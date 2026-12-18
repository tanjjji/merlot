package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const (
	sessionsOff   = "sessions are off: set sessions.enabled to true in settings.json"
	resumeUsage   = "usage: /resume [id]"
	newUsage      = "usage: /new"
	sessionLayout = "2006-01-02 15:04"
)

type SessionEntry struct {
	ID       string
	Modified time.Time
	Provider string
	Model    string
	Messages int
	Prompt   string
	Current  bool
}

type ResumeResult struct {
	Notice   string
	Warnings []string
	Restored bool
}

type SessionManager interface {
	Sessions() ([]SessionEntry, error)
	Resume(id string) (ResumeResult, error)
	New() (notice string, err error)
	Current() (id string, saved bool)
}

type sessionPicker struct {
	entries []SessionEntry
	cursor  int
}

func (m *Model) SetSessions(s SessionManager) {
	m.sessions = s
	m.refreshSession()
}

func (m *Model) runResumeCommand(args []string) {
	if m.sessions == nil {
		m.addEntry(&logEntry{kind: entryError, text: sessionsOff})
		return
	}
	switch len(args) {
	case 0:
		m.openSessionPicker()
	case 1:
		m.resume(args[0])
	default:
		m.addEntry(&logEntry{kind: entryError, text: resumeUsage})
	}
}

func (m *Model) runNewCommand(args []string) {
	if m.sessions == nil {
		m.addEntry(&logEntry{kind: entryError, text: sessionsOff})
		return
	}
	if len(args) > 0 {
		m.addEntry(&logEntry{kind: entryError, text: newUsage})
		return
	}
	notice, err := m.sessions.New()
	if err != nil {
		m.addEntry(&logEntry{kind: entryError, text: err.Error()})
		return
	}
	m.clearLog()
	m.usage = m.agent.Snapshot().SessionUsage
	m.refreshSession()
	m.Notify(notice)
}

func (m *Model) openSessionPicker() {
	entries, err := m.sessions.Sessions()
	if err != nil {
		m.addEntry(&logEntry{kind: entryError, text: err.Error()})
		return
	}
	if len(entries) == 0 {
		m.Notify("no saved sessions for this project yet")
		return
	}
	p := &sessionPicker{entries: entries}
	for i, e := range entries {
		if e.Current {
			p.cursor = i
		}
	}
	m.sessionPicker = p
}

func (m *Model) resume(id string) {
	r, err := m.sessions.Resume(id)
	if err != nil {
		m.addEntry(&logEntry{kind: entryError, text: err.Error()})
		return
	}
	if !r.Restored {
		m.Notify(r.Notice)
		return
	}
	m.clearLog()
	m.ShowHistory()
	m.Notify(r.Notice)
	for _, w := range r.Warnings {
		m.Warn(w)
	}
}

func (m *Model) clearLog() {
	m.log = nil
	m.addEntry(&logEntry{kind: entrySystem, text: helpText})
}

func (m *Model) handleSessionPickerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.sessionPicker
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
		m.sessionPicker = nil
	case "enter":
		e := p.entries[p.cursor]
		m.sessionPicker = nil
		m.resume(e.ID)
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) renderSessionPicker(width, height int) string {
	p := m.sessionPicker
	lines := []string{pickerTitleStyle.Render("Resume a session"), ""}

	first, last := pickerWindow(p.cursor, len(p.entries), max(height-len(lines), 1))
	for i := first; i < last; i++ {
		e := p.entries[i]
		cursor := "  "
		if i == p.cursor {
			cursor = pickerCursorStyle.Render("› ")
		}
		dot := "  "
		if e.Current {
			dot = pickerActiveStyle.Render("● ")
		}
		when := e.Modified.Local().Format(sessionLayout)
		if i == p.cursor {
			when = pickerCursorStyle.Render(when)
		}
		meta := fmt.Sprintf(" · %s · %s · ", modelLabel(e.Model, e.Provider), plural(e.Messages, "message"))
		line := cursor + dot + when + pickerMutedStyle.Render(meta) + strings.TrimSpace(e.Prompt)
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}

	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines[:height], "\n")
}

func pickerWindow(cursor, count, rows int) (first, last int) {
	if cursor >= rows {
		first = cursor - rows + 1
	}
	return first, min(first+rows, count)
}
