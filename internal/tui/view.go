package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

var (
	statusBarStyle  = lipgloss.NewStyle().Foreground(colorFaint)
	permissionStyle = lipgloss.NewStyle().Bold(true).Foreground(colorPending)
	processingStyle = lipgloss.NewStyle().Foreground(colorAgent)
)

func (m *Model) View() string {
	if !m.ready {
		return "initializing..."
	}

	var status string
	switch {
	case m.inspector != nil:
		pct := int(m.inspector.viewport.ScrollPercent() * 100)
		status = processingStyle.Render("● context") + statusBarStyle.Render(fmt.Sprintf("  ·  %d%%", pct))
	case m.picker != nil:
		status = processingStyle.Render("● choose a model")
	case m.sessionPicker != nil:
		status = processingStyle.Render("● choose a session")
	case m.pendingAsk != nil:
		status = permissionStyle.Render(fmt.Sprintf("● allow %s?", m.pendingAsk.toolName))
	case m.processing:
		status = processingStyle.Render("● working…") + statusBarStyle.Render("  Ctrl+C to cancel") + m.usageStatus()
	default:
		status = statusBarStyle.Render("ready")
		if m.active.Model != "" {
			status += statusBarStyle.Render("  ·  " + m.active.Model)
		}
		status += m.usageStatus()
	}
	if m.inspector == nil && !m.viewport.AtBottom() {
		pct := int(m.viewport.ScrollPercent() * 100)
		status += statusBarStyle.Render(pickFit(m.viewport.Width-ansi.StringWidth(status),
			fmt.Sprintf("  ·  scrolled %d%% (Ctrl+End: latest)", pct),
			fmt.Sprintf("  ·  %d%%", pct),
		))
	}

	width := m.viewport.Width
	help := pickFit(width,
		"↑/↓ PgUp/PgDn wheel: scroll  ·  /model: switch model  ·  /context: inspect  ·  Ctrl+C: cancel/quit",
		"↑/↓ PgUp/PgDn: scroll · /model · /context · ^C: quit",
		"^C: quit",
	)
	body := m.viewport.View()
	switch {
	case m.inspector != nil:
		help = pickFit(width,
			"↑/↓ PgUp/PgDn Home/End wheel: scroll  ·  Esc: close",
			"↑/↓ · PgUp/PgDn · Esc: close",
			"Esc: close",
		)
		body = m.inspector.viewport.View()
	case m.pendingAsk != nil:
		help = pickFit(width,
			"↑/↓: move  ·  Enter: select  ·  y/a/n: shortcut  ·  Esc: deny",
			"↑/↓ · Enter · Esc: deny",
		)
		body += "\n" + m.pendingAsk.menu.view(width)
	case m.picker != nil, m.sessionPicker != nil:
		help = pickFit(width,
			"↑/↓: move  ·  Enter: select  ·  Esc: cancel",
			"↑/↓ · Enter · Esc",
		)
		if m.picker != nil {
			body = m.renderPicker(width, m.viewport.Height)
		} else {
			body = m.renderSessionPicker(width, m.viewport.Height)
		}
	}

	// Each of these must stay on one line, or the layout below the viewport
	// grows and pushes the top of the screen out of view.
	screen := []string{
		body,
		ansi.Truncate(status, width, "…"),
		ansi.Truncate(m.textInput.View(), width, ""),
		statusBarStyle.Render(ansi.Truncate(help, width, "…")),
	}
	if m.header != "" {
		screen = append([]string{m.header}, screen...)
	}
	return strings.Join(screen, "\n")
}

// pickFit returns the first option that fits in width, else the last one.
func pickFit(width int, options ...string) string {
	for _, o := range options {
		if ansi.StringWidth(o) <= width {
			return o
		}
	}
	return options[len(options)-1]
}
