package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
)

const contextUsage = "usage: /context [save [file]]"

var contextHeadingStyle = lipgloss.NewStyle().Bold(true).Foreground(colorAgent)

type contextView struct {
	snapshot agent.Snapshot
	viewport viewport.Model
}

func (m *Model) runContextCommand(args string) {
	if args == "" {
		m.openContext()
		return
	}
	sub, path, _ := strings.Cut(args, " ")
	if sub != "save" {
		m.addEntry(&logEntry{kind: entryError, text: contextUsage})
		return
	}
	m.saveContext(strings.TrimSpace(path))
}

func (m *Model) openContext() {
	v := &contextView{
		snapshot: m.agent.Snapshot(),
		viewport: viewport.New(m.viewport.Width, m.viewport.Height),
	}
	v.viewport.SetContent(m.renderContext(v.snapshot, v.viewport.Width))
	m.inspector = v
}

func (m *Model) resizeContext() {
	v := m.inspector
	v.viewport.Width = m.viewport.Width
	v.viewport.Height = m.viewport.Height
	v.viewport.SetContent(m.renderContext(v.snapshot, v.viewport.Width))
	v.viewport.SetYOffset(v.viewport.YOffset)
}

func (m *Model) handleContextKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	vp := &m.inspector.viewport
	if scrollViewport(vp, msg) {
		return m, nil
	}
	switch msg.String() {
	case "home":
		vp.GotoTop()
	case "end":
		vp.GotoBottom()
	case "esc", "q":
		m.inspector = nil
	case "ctrl+c":
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) saveContext(path string) {
	if path == "" {
		path = "merlot-context-" + time.Now().Format("20060102-150405") + ".json"
	}
	path, err := resolvePath(path)
	if err == nil {
		err = m.agent.Snapshot().Save(path)
	}
	if err != nil {
		m.addEntry(&logEntry{kind: entryError, text: err.Error()})
		return
	}
	m.addEntry(&logEntry{kind: entrySystem, text: "context saved to " + path})
}

func resolvePath(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, rest)
	}
	return filepath.Abs(path)
}

func (m *Model) renderContext(s agent.Snapshot, screen int) string {
	width := max(screen, minContentWidth)
	b := s.Breakdown()

	title := "Context"
	if m.active.Model != "" {
		title += " · " + modelLabel(m.active.Model, m.active.Provider)
	}
	lines := []string{
		contextHeadingStyle.Render(title),
		"",
		"  last request  " + formatUsage(s.LastUsage),
		"  session       " + formatUsage(s.SessionUsage),
		"",
		gutterStyle.Render(fmt.Sprintf("  %-16s %6s %10s %10s", "", "items", "chars", "tokens")),
	}
	rows := []struct {
		name string
		size agent.Size
	}{
		{"System prompt", b.System},
		{"Instructions", b.Instructions},
		{"Skills", b.Skills},
		{"Tools", b.Tools},
		{"User text", b.UserText},
		{"Assistant text", b.AssistantText},
		{"Tool calls", b.ToolCalls},
		{"Tool results", b.ToolResults},
	}
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("  %-16s %6d %10s %10s", r.name, r.size.Items, groupDigits(r.size.Chars), groupDigits(r.size.Tokens)))
	}
	lines = append(lines, toolNameStyle.Render(fmt.Sprintf("  %-16s %6s %10s %10s", "Total", "", groupDigits(b.Total.Chars), groupDigits(b.Total.Tokens))))
	lines = append(lines, wrapIndented(tokenSource(b), width, 2, gutterStyle)...)

	lines = append(lines, "", contextRule(fmt.Sprintf("Instructions (%d)", len(s.Instructions)), width))
	if len(s.Instructions) == 0 {
		lines = append(lines, "  "+systemStyle.Render("none loaded"))
	}
	for _, f := range s.Instructions {
		meta := " · " + groupDigits(len([]rune(f.Content))) + " chars"
		if f.Truncated {
			meta += " · truncated"
		}
		lines = append(lines, "  "+toolNameStyle.Render(f.Path)+gutterStyle.Render(meta))
	}

	lines = append(lines, "", contextRule(fmt.Sprintf("Skills (%d)", len(s.Skills)), width))
	if len(s.Skills) == 0 {
		lines = append(lines, "  "+systemStyle.Render("none loaded"))
	}
	for _, sk := range s.Skills {
		meta := " · " + sk.Path
		if sk.Scope != "" {
			meta = " · " + sk.Scope + meta
		}
		lines = append(lines, "  "+toolNameStyle.Render(sk.Name)+gutterStyle.Render(meta))
		lines = append(lines, wrapIndented(sk.Description, width, 4, resultStyle)...)
	}

	lines = append(lines, "", contextRule("System prompt", width))
	lines = append(lines, wrapIndented(s.System, width, 2, commandStyle)...)

	lines = append(lines, "", contextRule(fmt.Sprintf("Tools (%d)", len(s.Tools)), width))
	for _, t := range s.Tools {
		lines = append(lines, "  "+toolNameStyle.Render(t.Name))
		lines = append(lines, wrapIndented(t.Description, width, 4, resultStyle)...)
		lines = append(lines, wrapIndented(prettyJSON(t.InputSchema), width, 4, commandStyle)...)
	}

	lines = append(lines, "", contextRule(fmt.Sprintf("Messages (%d)", len(s.Messages)), width))
	if len(s.Messages) == 0 {
		lines = append(lines, "  "+systemStyle.Render("no messages yet"))
	}
	for i, msg := range s.Messages {
		label := userLabelStyle
		if msg.Role == message.RoleAssistant {
			label = agentLabelStyle
		}
		lines = append(lines, "", label.Render(fmt.Sprintf("#%d %s", i+1, msg.Role)))
		for _, block := range msg.Content {
			lines = append(lines, renderContextBlock(block, width)...)
		}
	}

	return ansi.Hardwrap(strings.Join(lines, "\n"), screen, true)
}

func renderContextBlock(block message.ContentBlock, width int) []string {
	var header, body string
	style := resultStyle
	switch v := block.(type) {
	case message.TextBlock:
		header = "  " + gutterStyle.Render("text"+blockMeta(len([]rune(v.Text)), "", v.Signature))
		body, style = v.Text, commandStyle
	case message.ToolCallBlock:
		header = "  " + gutterStyle.Render("tool_call ") + toolNameStyle.Render(v.Name) +
			gutterStyle.Render(blockMeta(len([]rune(string(v.Input))), v.ID, v.Signature))
		body, style = prettyJSON(v.Input), commandStyle
	case message.ToolResultBlock:
		header = "  " + gutterStyle.Render("tool_result ") + toolNameStyle.Render(v.Name) +
			gutterStyle.Render(blockMeta(len([]rune(v.Content)), v.ToolCallID, ""))
		if v.IsError {
			header += resultErrStyle.Render(" · error")
			style = resultErrStyle
		}
		body = v.Content
	default:
		return nil
	}
	return append([]string{header}, wrapIndented(body, width, 4, style)...)
}

func blockMeta(chars int, id, signature string) string {
	meta := ""
	if id != "" {
		meta += " · id " + id
	}
	meta += " · " + groupDigits(chars) + " chars"
	if signature != "" {
		meta += " · signature " + groupDigits(len(signature)) + " B"
	}
	return meta
}

func wrapIndented(text string, width, n int, style lipgloss.Style) []string {
	pad := strings.Repeat(" ", n)
	text = strings.TrimRight(sanitize(text), "\n ")
	if text == "" {
		return []string{pad + gutterStyle.Render("(empty)")}
	}
	var out []string
	for _, l := range wrapLines(text, width-n) {
		out = append(out, pad+style.Render(l))
	}
	return out
}

func contextRule(title string, width int) string {
	fill := max(width-ansi.StringWidth(title)-4, 2)
	return ruleStyle.Render("── ") + contextHeadingStyle.Render(title) + ruleStyle.Render(" "+strings.Repeat("─", fill))
}

func tokenSource(b agent.Breakdown) string {
	switch {
	case b.Reported == 0:
		return "Tokens are estimated from text size: no usage has been reported for this conversation yet."
	case b.Total.Tokens == b.Reported:
		return "Tokens come from the usage the provider reported for the last request, split across sections by size."
	default:
		return fmt.Sprintf("%s tokens come from the usage the provider reported for the last request, split across sections by size; %s are estimated for what was added after it.",
			groupDigits(b.Reported), groupDigits(b.Total.Tokens-b.Reported))
	}
}

func formatUsage(u agent.Usage) string {
	if u == (agent.Usage{}) {
		return gutterStyle.Render("none reported")
	}
	return "in " + groupDigits(u.InputTokens) + " · out " + groupDigits(u.OutputTokens)
}

func (m *Model) usageStatus() string {
	if m.usage == (agent.Usage{}) {
		return ""
	}
	return statusBarStyle.Render("  ·  in " + compactCount(m.usage.InputTokens) + " / out " + compactCount(m.usage.OutputTokens))
}

func prettyJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return string(raw)
	}
	return buf.String()
}

func groupDigits(n int) string {
	s := strconv.Itoa(n)
	start := 0
	if n < 0 {
		start = 1
	}
	for i := len(s) - 3; i > start; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func compactCount(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 999_950:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	}
}
