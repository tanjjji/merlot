package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/message"
)

type failingRecorder struct{ err error }

func (r failingRecorder) Record(message.Message, *agent.Usage) error { return r.err }

func TestTurnDone_WarnsOnceWhenTheSessionStopsBeingSaved(t *testing.T) {
	m := newTestModel(t)
	m.agent.Recorder = failingRecorder{err: errors.New("session: write s.jsonl: no space left on device")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for range 2 {
		m.agent.RunTurn(ctx, "hi", nil)
		updated, _ := m.Update(turnDoneMsg{})
		m = updated.(*Model)
	}

	var warnings []string
	for _, e := range m.log {
		if e.kind == entryWarning {
			warnings = append(warnings, e.text)
		}
	}
	want := "session: write s.jsonl: no space left on device · this session is no longer being saved"
	if len(warnings) != 1 || warnings[0] != want {
		t.Errorf("warnings = %q, want only %q", warnings, want)
	}
}
