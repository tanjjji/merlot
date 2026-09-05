// Package tui implements a minimal Bubble Tea interface for the agent: a
// scrolling message/tool-call log, a text input, and an inline y/n prompt
// for permission asks.
package tui

import (
	"context"
	"encoding/json"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/tool"
)

// entryKind distinguishes log lines for styling in View.
type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryToolCall
	entryToolResult
	entryToolError
	entryPermission
	entrySystem
	entryError
)

type logEntry struct {
	kind entryKind
	text string
}

// pendingPermission holds an in-flight Ask decision the UI must resolve
// before the agent loop can continue. respond is read exactly once by the
// agent's PermissionAsker goroutine.
type pendingPermission struct {
	toolName    string
	description string
	respond     chan bool
}

// Model is the Bubble Tea model driving the whole TUI.
type Model struct {
	agent   *agent.Agent
	program *tea.Program // set by the caller after tea.NewProgram, so background goroutines can Send

	viewport  viewport.Model
	textInput textinput.Model
	log       []logEntry

	pendingAsk *pendingPermission
	processing bool
	ready      bool // viewport has received its first WindowSizeMsg

	cancelTurn context.CancelFunc // cancels the in-flight RunTurn on Ctrl+C

	err error
}

// --- messages sent between the agent's background goroutine and Update ---

type permissionRequestMsg struct {
	toolName    string
	description string
	respond     chan bool
}

type toolCallStartedMsg struct {
	name  string
	input json.RawMessage
}

type toolCallFinishedMsg struct {
	name   string
	result tool.Result
}

type turnDoneMsg struct {
	err error
}

func NewModel(a *agent.Agent) *Model {
	ti := textinput.New()
	ti.Placeholder = "Ask the agent to do something..."
	ti.Focus()
	ti.CharLimit = 4000

	vp := viewport.New(80, 20)

	m := &Model{
		agent:     a,
		textInput: ti,
		viewport:  vp,
	}
	m.appendLog(entrySystem, "Type a message and press Enter. Ctrl+C cancels the current turn; press again to quit.")
	return m
}

// SetProgram must be called with the *tea.Program returned by
// tea.NewProgram(m) before p.Run(), so background goroutines spawned by
// tool calls (permission asks) can deliver messages back into Update.
func (m *Model) SetProgram(p *tea.Program) {
	m.program = p
}

func (m *Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m *Model) acceptingInput() bool {
	return !m.processing && m.pendingAsk == nil
}
