package tui

import (
	"errors"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
)

const (
	headerTitle    = "◆ Merlot Harness"
	headerIndent   = "   "
	headerGap      = 4
	minSkillsWidth = 24
)

var (
	headerTitleStyle   = lipgloss.NewStyle().Bold(true).Foreground(colorAgent).Background(lipgloss.Color("236"))
	headerValueStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("252"))
	headerHeadingStyle = lipgloss.NewStyle().Bold(true).Foreground(colorAgent)
	headerScopeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	headerOKStyle      = lipgloss.NewStyle().Foreground(colorOK)
	headerNoStyle      = lipgloss.NewStyle().Foreground(colorFail)
)

type sessionInfo struct {
	system    bool
	setup     agent.Setup
	truncated map[string]bool
	messages  int
	tokens    int
	estimated bool
	recordErr error
	sessionID string
}

func (m *Model) refreshSession() {
	s := m.agent.Snapshot()
	b := s.Breakdown()
	info := sessionInfo{
		system:    s.System != "",
		setup:     s.Setup,
		truncated: map[string]bool{},
		messages:  len(s.Messages),
		tokens:    b.Total.Tokens,
		estimated: b.Total.Tokens != b.Reported,
	}
	for _, f := range s.Instructions {
		info.truncated[f.Path] = f.Truncated
	}
	info.recordErr = s.RecordErr
	if m.sessions != nil {
		info.sessionID = "new"
		if id, saved := m.sessions.Current(); saved {
			info.sessionID = id
		}
	}
	failed := s.RecordErr != nil && !errors.Is(s.RecordErr, m.session.recordErr)
	m.session = info
	m.layout()
	if failed {
		m.Warn(s.RecordErr.Error() + " · this session is no longer being saved")
	}
}

func (m *Model) renderHeader(width int) []string {
	s := m.session
	sep := gutterStyle.Render(" · ")

	title := ansi.Truncate(" "+headerTitle, width, "…")
	title = headerTitleStyle.Render(title + strings.Repeat(" ", max(width-ansi.StringWidth(title), 0)))

	model := headerNoStyle.Render("✗")
	if m.active.Model != "" {
		model = headerValueStyle.Render(m.active.Model)
	}
	model = " " + headerLabel("model") + model
	tokens := compactCount(s.tokens) + " tokens"
	if s.estimated {
		tokens = "~" + tokens
	}
	full := model + sep + headerLabel("context size") + commandStyle.Render(tokens+" · "+plural(s.messages, "message"))
	short := model + sep + headerLabel("context size") + commandStyle.Render(tokens)
	options := []string{full, short, model}
	if s.sessionID != "" {
		session := sep + headerLabel("session") + headerValueStyle.Render(s.sessionID)
		options = append([]string{full + session, short + session}, options...)
	}
	size := pickFit(width, options...)

	lines := []string{title, size, " " + headerHeadingStyle.Render("Starting context:")}
	for _, row := range s.contextRows(width - len(headerIndent)) {
		lines = append(lines, headerIndent+row)
	}
	lines = append(lines, ruleStyle.Render(strings.Repeat("─", max(width, 0))))
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "…")
	}
	return lines
}

func (s sessionInfo) contextRows(width int) []string {
	left := append([]string{commandStyle.Render("system prompt") + " " + checkMark(agent.Check{Loaded: s.system})},
		headerGroup("tools", s.setup.Tools, "", commandStyle, nil)...)
	files := headerGroup("context files", s.setup.Instructions, "- ", commandStyle, func(c agent.Check, _ int) string {
		if s.truncated[c.Name] {
			return gutterStyle.Render(" truncated")
		}
		return ""
	})
	skills := func(room int) []string {
		return headerGroup("skills", s.setup.Skills, "", headerScopeStyle, func(c agent.Check, used int) string {
			switch {
			case len(c.Items) == 0:
				return ""
			case c.Loaded:
				return " " + headerNames(c.Items, room-used-1, resultStyle)
			default:
				return gutterStyle.Render(" (") + headerNames(c.Items, room-used-3, gutterStyle) + gutterStyle.Render(")")
			}
		})
	}

	top := [][]string{left}
	if len(s.setup.Instructions) > 0 {
		top = append(top, files)
	}
	used := headerGap * (len(top) - 1)
	for _, b := range top {
		used += blockWidth(b)
	}

	var below []string
	switch {
	case len(s.setup.Skills) == 0:
	case width-used-headerGap >= minSkillsWidth:
		return columns(append(top, skills(width-used-headerGap))...)
	default:
		below = skills(width)
	}
	if used <= width {
		return append(columns(top...), below...)
	}
	var stacked []string
	for _, b := range top {
		stacked = append(stacked, b...)
	}
	return append(stacked, below...)
}

func headerGroup(title string, items []agent.Check, prefix string, nameStyle lipgloss.Style, extra func(c agent.Check, used int) string) []string {
	heading := gutterStyle.Render(title + ":")
	if len(items) == 0 {
		return []string{heading + " " + headerNoStyle.Render("✗")}
	}
	nameWidth := 0
	for _, c := range items {
		nameWidth = max(nameWidth, ansi.StringWidth(c.Name))
	}
	rows := []string{heading}
	for _, c := range items {
		row := "  " + gutterStyle.Render(prefix) + nameStyle.Render(c.Name) +
			strings.Repeat(" ", nameWidth-ansi.StringWidth(c.Name)) + " " + checkMark(c)
		if extra != nil {
			row += extra(c, ansi.StringWidth(row))
		}
		rows = append(rows, row)
	}
	return rows
}

func checkMark(c agent.Check) string {
	switch {
	case c.Loaded:
		return headerOKStyle.Render("✓")
	case c.Off:
		return headerNoStyle.Render("✗") + gutterStyle.Render(" off")
	default:
		return headerNoStyle.Render("✗")
	}
}

func columns(blocks ...[]string) []string {
	gap := strings.Repeat(" ", headerGap)
	parts := make([]string, 0, 2*len(blocks))
	for i, b := range blocks {
		if i > 0 {
			parts = append(parts, gap)
		}
		parts = append(parts, strings.Join(b, "\n"))
	}
	return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, parts...), "\n")
}

func blockWidth(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	return w
}

func headerLabel(name string) string {
	return gutterStyle.Render(name + ": ")
}

func headerNames(items []string, room int, style lipgloss.Style) string {
	if all := strings.Join(items, ", "); ansi.StringWidth(all) <= room {
		return style.Render(all)
	}
	shown := items[0]
	if ansi.StringWidth(shown)+len(" +")+len(strconv.Itoa(len(items)-1)) > room {
		return style.Render(strconv.Itoa(len(items)))
	}
	n := 1
	for ; n < len(items); n++ {
		next := shown + ", " + items[n]
		if ansi.StringWidth(next)+len(" +")+len(strconv.Itoa(len(items)-n-1)) > room {
			break
		}
		shown = next
	}
	return style.Render(shown) + gutterStyle.Render(" +"+strconv.Itoa(len(items)-n))
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
