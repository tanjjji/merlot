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

type entryKind int

const (
	entryUser entryKind = iota
	entryAssistant
	entryTool
	entrySystem
	entryError
	entryWarning
)

type toolStatus int

const (
	toolRunning toolStatus = iota
	toolAwaiting
	toolDone
	toolFailed
	toolDenied
)

// logEntry is one block of the conversation. A tool entry holds the call and,
// once it arrives, its result, so both render together.
type logEntry struct {
	kind entryKind
	text string

	toolName  string
	toolInput json.RawMessage
	status    toolStatus
	finished  bool
	result    string

	// Rendered markdown for assistant entries, cached per width.
	mdWidth int
	mdOut   string
}

type assistantTextMsg struct {
	text string
}

type usageMsg struct {
	session agent.Usage
}

type pendingPermission struct {
	toolName    string
	description string
	respond     chan agent.Decision
	menu        *menu
}

type Model struct {
	agent   *agent.Agent
	program *tea.Program

	viewport  viewport.Model
	textInput textinput.Model
	log       []*logEntry
	markdown  markdownRenderer

	switcher      ModelSwitcher
	picker        *modelPicker
	sessions      SessionManager
	sessionPicker *sessionPicker
	active        ModelEntry
	inspector     *contextView
	usage         agent.Usage
	session       sessionInfo
	header        string
	height        int

	pendingAsk    *pendingPermission
	processing    bool
	ready         bool
	startAtBottom bool

	cancelTurn context.CancelFunc

	err error
}

type permissionRequestMsg struct {
	toolName    string
	description string
	canRemember bool
	respond     chan agent.Decision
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

func NewModel(a *agent.Agent, switcher ModelSwitcher) *Model {
	ti := textinput.New()
	ti.Placeholder = "Ask the agent to do something..."
	ti.Focus()
	ti.CharLimit = 4000

	vp := viewport.New(80, 20)

	m := &Model{
		agent:     a,
		switcher:  switcher,
		textInput: ti,
		viewport:  vp,
	}
	m.refreshActiveModel()
	m.refreshSession()
	m.addEntry(&logEntry{kind: entrySystem, text: helpText})
	return m
}

const helpText = "Type a message and press Enter. /model switches the model; /resume picks up a saved session and /new starts a fresh one; /context shows what the model sees. Ctrl+C cancels the current turn; press again to quit."

func (m *Model) Notify(text string) {
	m.addEntry(&logEntry{kind: entrySystem, text: text})
}

func (m *Model) Warn(text string) {
	m.addEntry(&logEntry{kind: entryWarning, text: text})
}

func (m *Model) SetProgram(p *tea.Program) {
	m.program = p
}

func (m *Model) Init() tea.Cmd {
	return textinput.Blink
}

func (m *Model) acceptingInput() bool {
	return !m.processing && m.pendingAsk == nil && m.picker == nil && m.sessionPicker == nil && m.inspector == nil
}
