package agent

import (
	"context"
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
