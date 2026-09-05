package tui

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/tool"
)

const viewportHeaderFooterLines = 3 // input line + spacing, reserved at the bottom

func (m *Model) appendLog(kind entryKind, text string) {
	m.log = append(m.log, logEntry{kind: kind, text: text})
	if m.ready {
		m.viewport.SetContent(m.renderLog())
		m.viewport.GotoBottom()
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if !m.ready {
			m.viewport = viewport.New(msg.Width, msg.Height-viewportHeaderFooterLines)
			m.viewport.SetContent(m.renderLog())
			m.ready = true
		} else {
			m.viewport.Width = msg.Width
			m.viewport.Height = msg.Height - viewportHeaderFooterLines
		}
		m.textInput.Width = msg.Width
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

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
	// A pending permission prompt takes over the keyboard until resolved.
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
		m.appendLog(entryUser, input)
		m.processing = true

		// Context and the agent's progress callbacks are set up here, on
		// Update's single goroutine, and only read (never mutated) from the
		// Cmd's goroutine below — the goroutine spawn is what establishes
		// the happens-before edge that makes that safe.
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

// runTurnCmd runs the agent loop in its own goroutine (as every tea.Cmd
// does), so a blocking Provider.Complete call or a blocked PermissionAsker
// never freezes the UI's event loop. Progress is streamed back via
// m.program.Send from inside the agent's callbacks.
func (m *Model) runTurnCmd(ctx context.Context, cancel context.CancelFunc, input string) tea.Cmd {
	return func() tea.Msg {
		defer cancel()

		asker := func(toolName, description string) bool {
			respond := make(chan bool, 1)
			m.program.Send(permissionRequestMsg{toolName: toolName, description: description, respond: respond})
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
