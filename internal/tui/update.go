package tui

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/tool"
)

const footerLines = 3

func (m *Model) addEntry(e *logEntry) {
	m.log = append(m.log, e)
	m.refresh()
}

// refresh re-renders the log and keeps following the conversation only if
// the view was already at the bottom, so new output doesn't yank the user
// back down while they are reading earlier messages.
func (m *Model) refresh() {
	if !m.ready {
		return
	}
	follow := m.viewport.AtBottom()
	m.viewport.SetContent(m.renderLog())
	if follow {
		m.viewport.GotoBottom()
	}
}

func (m *Model) layout() {
	if !m.ready {
		return
	}
	lines := m.renderHeader(m.viewport.Width)
	footer := footerLines
	if m.pendingAsk != nil {
		footer += m.pendingAsk.menu.height()
	}
	lines = lines[:min(len(lines), max(m.height-footer-1, 0))]
	m.header = strings.Join(lines, "\n")

	follow := m.viewport.AtBottom()
	m.viewport.Height = max(m.height-len(lines)-footer, 1)
	m.viewport.SetContent(m.renderLog())
	if follow {
		m.viewport.GotoBottom()
	} else {
		m.viewport.SetYOffset(m.viewport.YOffset)
	}
	if m.inspector != nil {
		m.resizeContext()
	}
}

// openToolEntry returns the most recent tool entry for name still waiting
// for its result, or nil.
func (m *Model) openToolEntry(name string) *logEntry {
	for i := len(m.log) - 1; i >= 0; i-- {
		e := m.log[i]
		if e.kind == entryTool && !e.finished && e.toolName == name {
			return e
		}
	}
	return nil
}

// scrollViewport scrolls vp for keys the single-line input has no use for.
// It reports whether the key was consumed.
func scrollViewport(vp *viewport.Model, msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up":
		vp.ScrollUp(1)
	case "down":
		vp.ScrollDown(1)
	case "pgup":
		vp.PageUp()
	case "pgdown":
		vp.PageDown()
	case "ctrl+u":
		vp.HalfPageUp()
	case "ctrl+d":
		vp.HalfPageDown()
	case "ctrl+home":
		vp.GotoTop()
	case "ctrl+end":
		vp.GotoBottom()
	default:
		return false
	}
	return true
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
		if !m.ready {
			m.viewport = viewport.New(msg.Width, 1)
			m.ready = true
			m.layout()
			if m.startAtBottom {
				m.viewport.GotoBottom()
			} else {
				m.viewport.GotoTop()
			}
		} else {
			m.viewport.Width = msg.Width
			m.layout()
		}
		// The input draws its prompt and a trailing cursor cell beside the text.
		m.textInput.Width = max(msg.Width-ansi.StringWidth(m.textInput.Prompt)-1, 1)
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		vp := &m.viewport
		if m.inspector != nil {
			vp = &m.inspector.viewport
		}
		var cmd tea.Cmd
		*vp, cmd = vp.Update(msg)
		return m, cmd

	case permissionRequestMsg:
		options := []menuOption{{key: "y", label: "Yes"}}
		if msg.canRemember {
			options = append(options, menuOption{key: "a", label: "Yes, don't ask again for " + msg.toolName + " this session"})
		}
		options = append(options, menuOption{key: "n", label: "No"})
		m.pendingAsk = &pendingPermission{
			toolName:    msg.toolName,
			description: msg.description,
			respond:     msg.respond,
			menu:        newMenu("Allow "+msg.toolName+"?", options...),
		}
		m.layout()
		if e := m.openToolEntry(msg.toolName); e != nil {
			e.status = toolAwaiting
			m.refresh()
		}
		return m, nil

	case assistantTextMsg:
		m.addEntry(&logEntry{kind: entryAssistant, text: msg.text})
		return m, nil

	case usageMsg:
		m.usage = msg.session
		return m, nil

	case toolCallStartedMsg:
		m.addEntry(&logEntry{kind: entryTool, toolName: msg.name, toolInput: msg.input, status: toolRunning})
		return m, nil

	case toolCallFinishedMsg:
		e := m.openToolEntry(msg.name)
		if e == nil {
			// Unknown tools fail before a call is announced.
			e = &logEntry{kind: entryTool, toolName: msg.name, status: toolRunning}
			m.log = append(m.log, e)
		}
		e.finished = true
		e.result = msg.result.Content
		switch {
		case e.status == toolDenied:
		case msg.result.IsError:
			e.status = toolFailed
		default:
			e.status = toolDone
		}
		m.refresh()
		return m, nil

	case turnDoneMsg:
		m.processing = false
		m.cancelTurn = nil
		m.refreshSession()
		if msg.err != nil {
			m.err = msg.err
			m.addEntry(&logEntry{kind: entryError, text: msg.err.Error()})
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.picker != nil {
		return m.handlePickerKey(msg)
	}
	if m.sessionPicker != nil {
		return m.handleSessionPickerKey(msg)
	}
	if m.inspector != nil {
		return m.handleContextKey(msg)
	}

	if m.pendingAsk != nil {
		if k := msg.String(); k != "up" && k != "down" && scrollViewport(&m.viewport, msg) {
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			m.resolvePending(agent.Deny)
			return m, tea.Quit
		}
		switch m.pendingAsk.menu.update(msg) {
		case menuChosen:
			m.resolvePending(permissionDecision(m.pendingAsk.menu.selected().key))
		case menuCancelled:
			m.resolvePending(agent.Deny)
		}
		return m, nil
	}

	if scrollViewport(&m.viewport, msg) {
		return m, nil
	}

	switch msg.String() {
	case "ctrl+c":
		if m.processing && m.cancelTurn != nil {
			m.cancelTurn()
			return m, nil
		}
		return m, tea.Quit
	case "enter":
		if !m.acceptingInput() {
			return m, nil
		}
		input := m.textInput.Value()
		if input == "" {
			return m, nil
		}
		m.textInput.Reset()
		// Sending a message always jumps back to the latest output.
		m.viewport.GotoBottom()
		if strings.HasPrefix(input, "/") {
			m.runCommand(input)
			return m, nil
		}
		m.addEntry(&logEntry{kind: entryUser, text: input})
		m.processing = true

		ctx, cancel := context.WithCancel(context.Background())
		m.cancelTurn = cancel
		m.agent.OnAssistantText = func(text string) {
			m.program.Send(assistantTextMsg{text: text})
		}
		m.agent.OnToolCall = func(name string, in json.RawMessage) {
			m.program.Send(toolCallStartedMsg{name: name, input: in})
		}
		m.agent.OnToolResult = func(name string, result tool.Result) {
			m.program.Send(toolCallFinishedMsg{name: name, result: result})
		}
		m.agent.OnUsage = func(session agent.Usage) {
			m.program.Send(usageMsg{session: session})
		}

		return m, m.runTurnCmd(ctx, cancel, input)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func permissionDecision(key string) agent.Decision {
	switch key {
	case "y":
		return agent.AllowOnce
	case "a":
		return agent.AllowSession
	}
	return agent.Deny
}

func (m *Model) resolvePending(decision agent.Decision) {
	pending := m.pendingAsk
	m.pendingAsk = nil
	m.layout()
	if e := m.openToolEntry(pending.toolName); e != nil {
		e.status = toolRunning
		if decision == agent.Deny {
			e.status = toolDenied
		}
		m.refresh()
	}
	pending.respond <- decision
}

func (m *Model) runTurnCmd(ctx context.Context, cancel context.CancelFunc, input string) tea.Cmd {
	return func() tea.Msg {
		defer cancel()

		asker := func(req agent.PermissionRequest) agent.Decision {
			respond := make(chan agent.Decision, 1)
			m.program.Send(permissionRequestMsg{toolName: req.Tool, description: string(req.Input), canRemember: req.CanRemember, respond: respond})
			select {
			case decision := <-respond:
				return decision
			case <-ctx.Done():
				return agent.Deny
			}
		}

		err := m.agent.RunTurn(ctx, input, asker)
		return turnDoneMsg{err: err}
	}
}
