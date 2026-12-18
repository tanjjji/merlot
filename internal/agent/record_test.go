package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

type recorded struct {
	message message.Message
	usage   *Usage
}

type fakeRecorder struct {
	calls []recorded
	err   error
}

func (r *fakeRecorder) Record(m message.Message, usage *Usage) error {
	r.calls = append(r.calls, recorded{message: m, usage: usage})
	return r.err
}

func TestRunTurn_RecordsEveryMessageInOrder(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		withUsage(toolCallResponse("call_1", "Bash", `{"command":"true"}`), 100, 5),
		withUsage(textResponse("done"), 130, 2),
	}}
	a := newTestAgent(t.TempDir(), fp)
	rec := &fakeRecorder{}
	a.Recorder = rec

	if err := a.RunTurn(context.Background(), "run it", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if len(rec.calls) != len(a.History) || len(rec.calls) != 4 {
		t.Fatalf("recorded %d messages, history has %d; want 4", len(rec.calls), len(a.History))
	}
	wantUsage := []*Usage{nil, {InputTokens: 100, OutputTokens: 5}, nil, {InputTokens: 130, OutputTokens: 2}}
	for i, call := range rec.calls {
		if !reflect.DeepEqual(call.message, a.History[i]) {
			t.Errorf("record %d = %+v, want history entry %+v", i, call.message, a.History[i])
		}
		if !reflect.DeepEqual(call.usage, wantUsage[i]) {
			t.Errorf("record %d usage = %+v, want %+v", i, call.usage, wantUsage[i])
		}
	}
	if a.Snapshot().RecordErr != nil {
		t.Errorf("RecordErr = %v, want nil", a.Snapshot().RecordErr)
	}
}

func TestRunTurn_RecordFailureStopsRecordingButNotTheTurn(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Bash", `{"command":"true"}`),
		textResponse("done"),
	}}
	a := newTestAgent(t.TempDir(), fp)
	failure := errors.New("disk full")
	rec := &fakeRecorder{err: failure}
	a.Recorder = rec

	if err := a.RunTurn(context.Background(), "run it", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(a.History) != 4 {
		t.Errorf("history has %d messages, want 4", len(a.History))
	}
	if len(rec.calls) != 1 {
		t.Errorf("recorder called %d times, want 1", len(rec.calls))
	}
	if got := a.Snapshot().RecordErr; !errors.Is(got, failure) {
		t.Errorf("RecordErr = %v, want %v", got, failure)
	}

	a.Reset()
	if got := a.Snapshot().RecordErr; got != nil {
		t.Errorf("RecordErr after Reset = %v, want nil", got)
	}
}

func TestRestore_BringsBackHistoryAndUsage(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	rec := &fakeRecorder{}
	a.Recorder = rec
	msgs := []message.Message{text(message.RoleUser, "hi"), text(message.RoleAssistant, "hello"), text(message.RoleUser, "again")}

	closed := a.Restore(Restored{
		Messages:          msgs,
		LastUsage:         Usage{InputTokens: 40, OutputTokens: 3},
		LastUsageMessages: 2,
		SessionUsage:      Usage{InputTokens: 90, OutputTokens: 7},
	})

	if closed != 0 || len(rec.calls) != 0 {
		t.Errorf("closed %d tool calls and recorded %d messages, want none", closed, len(rec.calls))
	}
	snap := a.Snapshot()
	if !reflect.DeepEqual(snap.Messages, msgs) {
		t.Errorf("messages = %+v", snap.Messages)
	}
	if snap.LastUsage != (Usage{InputTokens: 40, OutputTokens: 3}) || snap.LastUsageMessages != 2 || snap.SessionUsage != (Usage{InputTokens: 90, OutputTokens: 7}) {
		t.Errorf("usage = last %+v covering %d, session %+v", snap.LastUsage, snap.LastUsageMessages, snap.SessionUsage)
	}
	if b := snap.Breakdown(); b.Reported != 43 {
		t.Errorf("breakdown reported %d tokens, want the restored 43", b.Reported)
	}

	msgs[0] = text(message.RoleUser, "changed")
	if a.History[0].Text() != "hi" {
		t.Error("history shares its backing array with the restored messages")
	}
}

func TestRestore_ClosesToolCallsLeftWithoutResults(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	rec := &fakeRecorder{}
	a.Recorder = rec
	pending := toolCallResponse("c1", "Bash", `{"command":"sleep 100"}`).Message
	pending.Content = append(pending.Content, message.ToolCallBlock{ID: "c2", Name: "Skill", Input: json.RawMessage(`{}`)})

	closed := a.Restore(Restored{Messages: []message.Message{text(message.RoleUser, "go"), pending}})

	if closed != 2 || len(a.History) != 3 {
		t.Fatalf("closed %d, history %d; want 2 closed and a results message", closed, len(a.History))
	}
	want := message.Message{Role: message.RoleUser, Content: []message.ContentBlock{
		message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: InterruptedResult, IsError: true},
		message.ToolResultBlock{ToolCallID: "c2", Name: "Skill", Content: InterruptedResult, IsError: true},
	}}
	if !reflect.DeepEqual(a.History[2], want) {
		t.Errorf("results = %+v", a.History[2])
	}
	if len(rec.calls) != 1 || !reflect.DeepEqual(rec.calls[0].message, want) || rec.calls[0].usage != nil {
		t.Errorf("recorded %+v, want only the results message", rec.calls)
	}
}

func TestRunTurn_DeniedResultUsesTheExportedText(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("c1", "Bash", `{"command":"true"}`),
		textResponse("ok"),
	}}
	a := newTestAgent(t.TempDir(), fp)
	if err := a.RunTurn(context.Background(), "go", alwaysDeny); err != nil {
		t.Fatal(err)
	}
	if r, ok := toolResultFor(a, "c1"); !ok || r.Content != DeniedResult || !r.IsError {
		t.Errorf("result = %+v, want the DeniedResult error", r)
	}
}

func TestNewSession_ClearsHistoryAndUsage(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	a.Restore(Restored{
		Messages:          []message.Message{text(message.RoleUser, "hi")},
		LastUsage:         Usage{InputTokens: 5, OutputTokens: 1},
		LastUsageMessages: 1,
		SessionUsage:      Usage{InputTokens: 50, OutputTokens: 9},
	})

	a.NewSession()

	snap := a.Snapshot()
	if len(snap.Messages) != 0 || snap.LastUsage != (Usage{}) || snap.LastUsageMessages != 0 || snap.SessionUsage != (Usage{}) {
		t.Errorf("snapshot after NewSession = %+v", snap)
	}
}
