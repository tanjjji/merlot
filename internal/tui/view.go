package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	userStyle       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	assistantStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	toolCallStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Italic(true)
	toolResultStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	toolErrorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	permissionStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	systemStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Italic(true)
	errorStyle      = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))

	statusBarStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
)

func styleFor(kind entryKind) lipgloss.Style {
	switch kind {
	case entryUser:
		return userStyle
	case entryAssistant:
		return assistantStyle
	case entryToolCall:
		return toolCallStyle
	case entryToolResult:
		return toolResultStyle
	case entryToolError:
		return toolErrorStyle
	case entryPermission:
		return permissionStyle
	case entrySystem:
		return systemStyle
	case entryError:
		return errorStyle
	default:
		return lipgloss.NewStyle()
	}
}

func prefixFor(kind entryKind) string {
	switch kind {
	case entryUser:
		return "you> "
	case entryAssistant:
		return "agent> "
	default:
		return ""
	}
}

func (m *Model) renderLog() string {
	lines := make([]string, 0, len(m.log))
	for _, e := range m.log {
		style := styleFor(e.kind)
		lines = append(lines, style.Render(prefixFor(e.kind)+e.text))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) View() string {
	if !m.ready {
		return "initializing..."
	}

	var status string
	switch {
	case m.pendingAsk != nil:
		status = permissionStyle.Render(fmt.Sprintf("awaiting permission: %s [y/n]", m.pendingAsk.toolName))
	case m.processing:
		status = statusBarStyle.Render("thinking... (Ctrl+C to cancel)")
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
