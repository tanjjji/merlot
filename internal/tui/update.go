package tui

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/tool"
)

const viewportHeaderFooterLines = 3

// appendLog adds an entry and keeps following the conversation only if the
// view was already at the bottom, so new output doesn't yank the user back
// down while they are reading earlier messages.
func (m *Model) appendLog(kind entryKind, text string) {
	m.log = append(m.log, logEntry{kind: kind, text: text})
	if m.ready {
		follow := m.viewport.AtBottom()
		m.viewport.SetContent(m.renderLog())
		if follow {
			m.viewport.GotoBottom()
		}
	}
}

// handleScrollKey scrolls the conversation for keys the single-line input
// has no use for. It reports whether the key was consumed.
func (m *Model) handleScrollKey(msg tea.KeyMsg) bool {
	switch msg.String() {
	case "up":
		m.viewport.ScrollUp(1)
	case "down":
		m.viewport.ScrollDown(1)
	case "pgup":
		m.viewport.PageUp()
	case "pgdown":
		m.viewport.PageDown()
	case "ctrl+u":
		m.viewport.HalfPageUp()
	case "ctrl+d":
		m.viewport.HalfPageDown()
	case "ctrl+home":
		m.viewport.GotoTop()
	case "ctrl+end":
		m.viewport.GotoBottom()
	default:
		return false
	}
	return true
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.ready {
			m.viewport = viewport.New(msg.Width, msg.Height-viewportHeaderFooterLines)
			m.viewport.SetContent(m.renderLog())
			m.ready = true
		} else {
			follow := m.viewport.AtBottom()
			m.viewport.Width = msg.Width
			m.viewport.Height = msg.Height - viewportHeaderFooterLines
			if follow {
				m.viewport.GotoBottom()
			} else {
				// Re-clamp the offset to the new height.
				m.viewport.SetYOffset(m.viewport.YOffset)
			}
		}
		m.textInput.Width = msg.Width
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd

	case permissionRequestMsg:
		m.pendingAsk = &pendingPermission{toolName: msg.toolName, description: msg.description, respond: msg.respond}
		m.appendLog(entryPermission, fmt.Sprintf("permission needed for %s: %s  [y/n]", msg.toolName, msg.description))
		return m, nil

	case toolCallStartedMsg:
		m.appendLog(entryToolCall, fmt.Sprintf("→ %s(%s)", msg.name, summarizeInput(msg.input)))
		return m, nil

	case toolCallFinishedMsg:
		kind := entryToolResult
		if msg.result.IsError {
			kind = entryToolError
		}
		m.appendLog(kind, fmt.Sprintf("  %s", truncateForDisplay(msg.result.Content)))
		return m, nil

	case turnDoneMsg:
		m.processing = false
		m.cancelTurn = nil
		if msg.err != nil {
			m.err = msg.err
			m.appendLog(entryError, msg.err.Error())
		} else if len(m.agent.History) > 0 {
			last := m.agent.History[len(m.agent.History)-1]
			if text := last.Text(); text != "" {
				m.appendLog(entryAssistant, text)
			}
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.handleScrollKey(msg) {
		return m, nil
	}

	if m.pendingAsk != nil {
		switch msg.String() {
		case "y", "Y":
			m.resolvePending(true)
		case "n", "N", "esc":
			m.resolvePending(false)
		case "ctrl+c":
			m.resolvePending(false)
			return m, tea.Quit
		}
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
		m.appendLog(entryUser, input)
		m.processing = true

		ctx, cancel := context.WithCancel(context.Background())
		m.cancelTurn = cancel
		m.agent.OnToolCall = func(name string, in json.RawMessage) {
			m.program.Send(toolCallStartedMsg{name: name, input: in})
		}
		m.agent.OnToolResult = func(name string, result tool.Result) {
			m.program.Send(toolCallFinishedMsg{name: name, result: result})
		}

		return m, m.runTurnCmd(ctx, cancel, input)
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	return m, cmd
}

func (m *Model) resolvePending(approved bool) {
	pending := m.pendingAsk
	m.pendingAsk = nil
	verdict := "denied"
	if approved {
		verdict = "approved"
	}
	m.appendLog(entryPermission, fmt.Sprintf("  %s: %s", verdict, pending.toolName))
	pending.respond <- approved
}

func (m *Model) runTurnCmd(ctx context.Context, cancel context.CancelFunc, input string) tea.Cmd {
	return func() tea.Msg {
		defer cancel()

		asker := func(toolName string, input json.RawMessage) bool {
			respond := make(chan bool, 1)
			m.program.Send(permissionRequestMsg{toolName: toolName, description: string(input), respond: respond})
			select {
			case approved := <-respond:
				return approved
			case <-ctx.Done():
				return false
			}
		}

		err := m.agent.RunTurn(ctx, input, asker)
		return turnDoneMsg{err: err}
	}
}

func summarizeInput(input json.RawMessage) string {
	const maxLen = 100
	s := string(input)
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

func truncateForDisplay(s string) string {
	const maxLen = 2000
	if len(s) > maxLen {
		return s[:maxLen] + "\n... [truncated for display]"
	}
	return s
}
