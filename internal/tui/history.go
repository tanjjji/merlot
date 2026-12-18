package tui

import (
	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
)

func (m *Model) ShowHistory() {
	s := m.agent.Snapshot()
	results := map[string]message.ToolResultBlock{}
	for _, msg := range s.Messages {
		for _, block := range msg.Content {
			if r, ok := block.(message.ToolResultBlock); ok {
				results[r.ToolCallID] = r
			}
		}
	}

	for _, msg := range s.Messages {
		if text := msg.Text(); text != "" {
			kind := entryUser
			if msg.Role == message.RoleAssistant {
				kind = entryAssistant
			}
			m.log = append(m.log, &logEntry{kind: kind, text: text})
		}
		for _, block := range msg.Content {
			call, ok := block.(message.ToolCallBlock)
			if !ok {
				continue
			}
			e := &logEntry{kind: entryTool, toolName: call.Name, toolInput: call.Input, finished: true, status: toolFailed}
			if r, ok := results[call.ID]; ok {
				e.result = r.Content
				e.status = replayedStatus(r)
			}
			m.log = append(m.log, e)
		}
	}
	m.usage = s.SessionUsage
	m.startAtBottom = true
	m.refreshSession()
	if m.ready {
		m.viewport.GotoBottom()
	}
}

func replayedStatus(r message.ToolResultBlock) toolStatus {
	switch {
	case r.IsError && r.Content == agent.DeniedResult:
		return toolDenied
	case r.IsError:
		return toolFailed
	default:
		return toolDone
	}
}
