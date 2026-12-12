package tui

import (
	"fmt"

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
	case m.picker != nil:
		status = processingStyle.Render("● choose a model")
	case m.pendingAsk != nil:
		status = permissionStyle.Render(fmt.Sprintf("● allow %s? y / n", m.pendingAsk.toolName))
	case m.processing:
		status = processingStyle.Render("● working…") + statusBarStyle.Render("  Ctrl+C to cancel")
	default:
		status = statusBarStyle.Render("ready")
		if m.activeModel != "" {
			status += statusBarStyle.Render("  ·  " + m.activeModel)
		}
	}
	if !m.viewport.AtBottom() {
		pct := int(m.viewport.ScrollPercent() * 100)
		status += statusBarStyle.Render(pickFit(m.viewport.Width-ansi.StringWidth(status),
			fmt.Sprintf("  ·  scrolled %d%% (Ctrl+End: latest)", pct),
			fmt.Sprintf("  ·  %d%%", pct),
		))
	}

	width := m.viewport.Width
	help := pickFit(width,
		"↑/↓ PgUp/PgDn wheel: scroll  ·  /model: switch model  ·  Ctrl+C: cancel/quit",
		"↑/↓ PgUp/PgDn: scroll · /model · ^C: quit",
		"^C: quit",
	)
	body := m.viewport.View()
	if m.picker != nil {
		help = pickFit(width,
			"↑/↓: move  ·  Enter: select  ·  Esc: cancel",
			"↑/↓ · Enter · Esc",
		)
		body = m.renderPicker(width, m.viewport.Height)
	}

	// Each of these must stay on one line, or the layout below the viewport
	// grows and pushes the top of the screen out of view.
	return fmt.Sprintf("%s\n%s\n%s\n%s",
		body,
		ansi.Truncate(status, width, "…"),
		ansi.Truncate(m.textInput.View(), width, ""),
		statusBarStyle.Render(ansi.Truncate(help, width, "…")),
	)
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
