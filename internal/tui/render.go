package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	maxResultLines = 12
	maxInputLines  = 6
)

var (
	colorUser    = lipgloss.Color("39")
	colorAgent   = lipgloss.Color("141")
	colorOK      = lipgloss.Color("42")
	colorPending = lipgloss.Color("214")
	colorFail    = lipgloss.Color("203")
	colorMuted   = lipgloss.Color("244")
	colorFaint   = lipgloss.Color("240")

	userBlockStyle = lipgloss.NewStyle().
			Border(lipgloss.ThickBorder(), false, false, false, true).
			BorderForeground(colorUser).
			PaddingLeft(1)
	userLabelStyle  = lipgloss.NewStyle().Bold(true).Foreground(colorUser)
	agentLabelStyle = lipgloss.NewStyle().Bold(true).Foreground(colorAgent)
	toolNameStyle   = lipgloss.NewStyle().Bold(true)
	commandStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	promptStyle     = lipgloss.NewStyle().Foreground(colorFaint)
	resultStyle     = lipgloss.NewStyle().Foreground(colorMuted)
	resultErrStyle  = lipgloss.NewStyle().Foreground(colorFail)
	gutterStyle     = lipgloss.NewStyle().Foreground(colorFaint)
	systemStyle     = lipgloss.NewStyle().Foreground(colorFaint).Italic(true)
	errorStyle      = lipgloss.NewStyle().Bold(true).Foreground(colorFail)
	warningStyle    = lipgloss.NewStyle().Foreground(colorPending)
	ruleStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("237"))
)

// minContentWidth keeps layouts sane in absurdly narrow terminals; below it
// the final hard wrap still keeps every line inside the screen.
const minContentWidth = 20

func (m *Model) contentWidth() int {
	w := m.viewport.Width
	if w <= 0 {
		return 80
	}
	return w
}

func (m *Model) renderLog() string {
	screen := m.contentWidth()
	width := max(screen, minContentWidth)
	blocks := make([]string, 0, len(m.log)*2)
	for i, e := range m.log {
		// A rule before each user message splits the log into turns.
		if e.kind == entryUser && i > 0 {
			blocks = append(blocks, ruleStyle.Render(strings.Repeat("─", width)))
		}
		blocks = append(blocks, m.renderEntry(e, width))
	}
	// Safety net: nothing may run past the right edge of the terminal, so
	// whatever a renderer left too long is broken at the screen width.
	return ansi.Hardwrap(strings.Join(blocks, "\n\n"), screen, true)
}

func (m *Model) renderEntry(e *logEntry, width int) string {
	switch e.kind {
	case entryUser:
		body := lipgloss.NewStyle().Width(width - 2).Render(e.text)
		return userBlockStyle.Render(userLabelStyle.Render("You") + "\n" + body)
	case entryAssistant:
		return agentLabelStyle.Render("◆ merlot") + "\n" + indent(m.renderMarkdown(e, width-2), 2)
	case entryTool:
		return renderTool(e, width)
	case entryError:
		return errorStyle.Width(width).Render("✗ " + e.text)
	case entryWarning:
		return warningStyle.Width(width).Render("! " + e.text)
	default:
		return systemStyle.Width(width).Render(e.text)
	}
}

// renderTool draws a call and its result as one unit:
//
//	● Bash  done
//	  $ ls -la
//	  ⎿ total 8
//	    … +20 lines
func renderTool(e *logEntry, width int) string {
	dot, label := toolBadge(e.status)
	header := dot + " " + toolNameStyle.Render(e.toolName)
	if label != "" {
		// Put the status on its own line when it doesn't fit beside the name.
		if ansi.StringWidth(header)+2+ansi.StringWidth(label) <= width {
			header += "  " + label
		} else {
			header += "\n  " + label
		}
	}
	lines := []string{header}

	if in := formatToolInput(e.toolInput); in != "" {
		wrapped := wrapLines(in, width-4)
		wrapped, hidden := capLines(wrapped, maxInputLines)
		for i, l := range wrapped {
			prefix := "    "
			if i == 0 {
				prefix = "  " + promptStyle.Render("$ ")
			}
			lines = append(lines, prefix+commandStyle.Render(l))
		}
		if hidden > 0 {
			lines = append(lines, "    "+gutterStyle.Render(fmt.Sprintf("… +%d lines", hidden)))
		}
	}

	if e.finished {
		style := resultStyle
		if e.status == toolFailed || e.status == toolDenied {
			style = resultErrStyle
		}
		out := strings.TrimRight(sanitize(e.result), "\n ")
		if out == "" {
			out = "(no output)"
		}
		wrapped, hidden := capLines(wrapLines(out, width-4), maxResultLines)
		for i, l := range wrapped {
			prefix := "    "
			if i == 0 {
				prefix = "  " + gutterStyle.Render("⎿ ")
			}
			lines = append(lines, prefix+style.Render(l))
		}
		if hidden > 0 {
			lines = append(lines, "    "+gutterStyle.Render(fmt.Sprintf("… +%d lines", hidden)))
		}
	}
	return strings.Join(lines, "\n")
}

func toolBadge(s toolStatus) (dot, label string) {
	switch s {
	case toolAwaiting:
		return lipgloss.NewStyle().Foreground(colorPending).Render("●"),
			lipgloss.NewStyle().Bold(true).Foreground(colorPending).Render("waiting for approval · y / n")
	case toolDone:
		return lipgloss.NewStyle().Foreground(colorOK).Render("●"), ""
	case toolFailed:
		return lipgloss.NewStyle().Foreground(colorFail).Render("●"), resultErrStyle.Render("failed")
	case toolDenied:
		return lipgloss.NewStyle().Foreground(colorFail).Render("●"), resultErrStyle.Render("denied")
	default:
		return lipgloss.NewStyle().Foreground(colorPending).Render("●"), gutterStyle.Render("running…")
	}
}

// formatToolInput shows a shell command as-is and any other input as JSON.
func formatToolInput(input json.RawMessage) string {
	if len(input) == 0 {
		return ""
	}
	var fields map[string]any
	if err := json.Unmarshal(input, &fields); err == nil {
		if cmd, ok := fields["command"].(string); ok && len(fields) == 1 {
			return cmd
		}
		if cmd, ok := fields["command"].(string); ok {
			delete(fields, "command")
			rest, _ := json.Marshal(fields)
			return cmd + "\n" + string(rest)
		}
	}
	return string(input)
}

// sanitize strips escape sequences and carriage returns from tool output so
// it can't repaint the TUI, and expands tabs to keep columns aligned.
func sanitize(s string) string {
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	return strings.ReplaceAll(s, "\t", "    ")
}

func wrapLines(s string, width int) []string {
	if width < 10 {
		width = 10
	}
	return strings.Split(ansi.Wrap(s, width, ""), "\n")
}

func capLines(lines []string, max int) ([]string, int) {
	if len(lines) <= max {
		return lines, 0
	}
	return lines[:max], len(lines) - max
}

func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = pad + l
	}
	return strings.Join(lines, "\n")
}

// markdownRenderer holds a glamour renderer for the current wrap width.
type markdownRenderer struct {
	width int
	r     *glamour.TermRenderer
}

func (mr *markdownRenderer) get(width int) *glamour.TermRenderer {
	if mr.r != nil && mr.width == width {
		return mr.r
	}
	cfg := styles.DarkStyleConfig
	zero := uint(0)
	cfg.Document.Margin = &zero
	cfg.Document.BlockPrefix = ""
	cfg.Document.BlockSuffix = ""
	r, err := glamour.NewTermRenderer(glamour.WithStyles(cfg), glamour.WithWordWrap(width))
	if err != nil {
		return nil
	}
	mr.r, mr.width = r, width
	return r
}

func (m *Model) renderMarkdown(e *logEntry, width int) string {
	if width < 20 {
		width = 20
	}
	if e.mdOut != "" && e.mdWidth == width {
		return e.mdOut
	}
	out := e.text
	if r := m.markdown.get(width); r != nil {
		if rendered, err := r.Render(e.text); err == nil {
			// glamour wraps on spaces only; long words, URLs and code
			// lines still need breaking at the width.
			out = ansi.Hardwrap(strings.Trim(rendered, "\n"), width, true)
		}
	}
	e.mdOut, e.mdWidth = out, width
	return out
}
