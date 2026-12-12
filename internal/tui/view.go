package tui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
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
	case m.pendingAsk != nil:
		status = permissionStyle.Render(fmt.Sprintf("● allow %s? y / n", m.pendingAsk.toolName))
	case m.processing:
		status = processingStyle.Render("● working…") + statusBarStyle.Render("  Ctrl+C to cancel")
	default:
		status = statusBarStyle.Render("ready")
	}
	if !m.viewport.AtBottom() {
		status += statusBarStyle.Render(fmt.Sprintf("  ·  scrolled %d%% (Ctrl+End: latest)", int(m.viewport.ScrollPercent()*100)))
	}

	return fmt.Sprintf("%s\n%s\n%s\n%s",
		m.viewport.View(),
		status,
		m.textInput.View(),
		statusBarStyle.Render("↑/↓ PgUp/PgDn wheel: scroll  ·  Ctrl+C: cancel/quit"),
	)
}
