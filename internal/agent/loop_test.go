package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/tool"
)

type fakeProvider struct {
	responses []provider.CompleteResponse
	calls     int
	requests  []provider.CompleteRequest
}

func (f *fakeProvider) Complete(ctx context.Context, req provider.CompleteRequest) (provider.CompleteResponse, error) {
	f.requests = append(f.requests, req)
	if f.calls >= len(f.responses) {
		return provider.CompleteResponse{}, errors.New("fakeProvider: no more scripted responses")
	}
	resp := f.responses[f.calls]
	f.calls++
	return resp, nil
}

func textResponse(text string) provider.CompleteResponse {
	return provider.CompleteResponse{
		Message:    message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{message.TextBlock{Text: text}}},
		StopReason: provider.StopEndTurn,
	}
}

func toolCallResponse(id, name, input string) provider.CompleteResponse {
	return provider.CompleteResponse{
		Message: message.Message{Role: message.RoleAssistant, Content: []message.ContentBlock{
			message.ToolCallBlock{ID: id, Name: name, Input: json.RawMessage(input)},
		}},
		StopReason: provider.StopToolUse,
	}
}

func alwaysApprove(string, json.RawMessage) bool { return true }
func alwaysDeny(string, json.RawMessage) bool    { return false }

func newTestAgent(dir string, p provider.Provider) *Agent {
	registry := tool.NewRegistry()
	registry.Register(&tool.BashTool{WorkDir: dir})
	return New(p, registry)
}

func toolResultFor(a *Agent, callID string) (message.ToolResultBlock, bool) {
	for _, m := range a.History {
		for _, b := range m.Content {
			if tr, ok := b.(message.ToolResultBlock); ok && tr.ToolCallID == callID {
				return tr, true
			}
		}
	}
	return message.ToolResultBlock{}, false
}

func TestRunTurn_TextOnlyReply(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{textResponse("hello there")}}
	a := newTestAgent(t.TempDir(), fp)

	if err := a.RunTurn(context.Background(), "hi", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if fp.calls != 1 {
		t.Errorf("expected 1 provider call, got %d", fp.calls)
	}
	if last := a.History[len(a.History)-1]; last.Text() != "hello there" {
		t.Errorf("final message = %q, want %q", last.Text(), "hello there")
	}
}

func TestRunTurn_ApprovedBashRunsAndContinues(t *testing.T) {
	dir := t.TempDir()
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Bash", `{"command":"printf new > out.txt"}`),
		textResponse("done"),
	}}
	a := newTestAgent(dir, fp)

	var asked []string
	asker := func(name string, _ json.RawMessage) bool {
		asked = append(asked, name)
		return true
	}

	if err := a.RunTurn(context.Background(), "write out.txt", asker); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if fp.calls != 2 {
		t.Errorf("expected 2 provider calls, got %d", fp.calls)
	}
	if len(asked) != 1 || asked[0] != "Bash" {
		t.Errorf("expected exactly one ask for Bash, got %v", asked)
	}
	data, err := os.ReadFile(filepath.Join(dir, "out.txt"))
	if err != nil || string(data) != "new" {
		t.Errorf("out.txt = %q (err %v), want %q", data, err, "new")
	}
}

func TestRunTurn_DeniedBashIsReportedAndTurnContinues(t *testing.T) {
	dir := t.TempDir()
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Bash", `{"command":"printf new > out.txt"}`),
		textResponse("ok, I won't"),
	}}
	a := newTestAgent(dir, fp)

	if err := a.RunTurn(context.Background(), "write out.txt", alwaysDeny); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "out.txt")); !os.IsNotExist(err) {
		t.Errorf("expected out.txt not to exist, stat err = %v", err)
	}
	tr, ok := toolResultFor(a, "call_1")
	if !ok {
		t.Fatal("expected a tool result for the denied call in history")
	}
	if !tr.IsError {
		t.Error("expected denied tool result to be marked IsError")
	}
	if tr.Name != "Bash" {
		t.Errorf("tool result name = %q, want %q", tr.Name, "Bash")
	}
}

func TestRunTurn_HitsIterationCeiling(t *testing.T) {
	var responses []provider.CompleteResponse
	for i := 0; i < 10; i++ {
		responses = append(responses, toolCallResponse("call", "Bash", `{"command":"true"}`))
	}
	fp := &fakeProvider{responses: responses}
	a := newTestAgent(t.TempDir(), fp)
	a.MaxIterations = 3

	if err := a.RunTurn(context.Background(), "loop forever", alwaysApprove); err == nil {
		t.Fatal("expected an error from hitting the iteration ceiling")
	}
	if fp.calls != 3 {
		t.Errorf("expected exactly 3 provider calls, got %d", fp.calls)
	}
}

func TestRunTurn_UnknownToolReturnsErrorResult(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "DoesNotExist", `{}`),
		textResponse("ok"),
	}}
	a := newTestAgent(t.TempDir(), fp)

	if err := a.RunTurn(context.Background(), "do something", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	tr, ok := toolResultFor(a, "call_1")
	if !ok || !tr.IsError {
		t.Errorf("expected an error tool result for the unknown tool, got %+v (found %v)", tr, ok)
	}
}

func TestRunTurn_ContextCancellationStopsLoop(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{textResponse("unreachable")}}
	a := newTestAgent(t.TempDir(), fp)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := a.RunTurn(ctx, "hi", alwaysApprove); err == nil {
		t.Fatal("expected an error from a cancelled context")
	}
}

func TestRunTurn_ReportsAssistantTextAlongsideToolCalls(t *testing.T) {
	dir := t.TempDir()
	withText := toolCallResponse("call_1", "Bash", `{"command":"true"}`)
	withText.Message.Content = append([]message.ContentBlock{message.TextBlock{Text: "checking first"}}, withText.Message.Content...)
	fp := &fakeProvider{responses: []provider.CompleteResponse{withText, textResponse("done")}}
	a := newTestAgent(dir, fp)

	var got []string
	a.OnAssistantText = func(text string) { got = append(got, text) }

	if err := a.RunTurn(context.Background(), "go", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(got) != 2 || got[0] != "checking first" || got[1] != "done" {
		t.Errorf("expected both assistant texts in order, got %q", got)
	}
}

func TestReset_ClearsHistory(t *testing.T) {
	a := New(&fakeProvider{}, tool.NewRegistry())
	a.History = []message.Message{{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "hi"}}}}
	a.lastUsage = Usage{InputTokens: 10, OutputTokens: 2}
	a.lastUsageCover = 1
	a.sessionUsage = Usage{InputTokens: 30, OutputTokens: 6}
	a.Reset()
	if len(a.History) != 0 {
		t.Errorf("expected empty history, got %d messages", len(a.History))
	}
	snap := a.Snapshot()
	if snap.LastUsage != (Usage{}) || snap.LastUsageMessages != 0 {
		t.Errorf("expected the last request's usage to be cleared, got %+v covering %d", snap.LastUsage, snap.LastUsageMessages)
	}
	if snap.SessionUsage != (Usage{InputTokens: 30, OutputTokens: 6}) {
		t.Errorf("expected the session usage to survive a reset, got %+v", snap.SessionUsage)
	}
}

func TestSystem_WithoutInstructionsIsTheBasePrompt(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{textResponse("ok")}}
	a := newTestAgent(t.TempDir(), fp)
	if err := a.RunTurn(context.Background(), "hi", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if got := fp.requests[0].System; got != systemPrompt {
		t.Errorf("system = %q, want the base prompt", got)
	}
}

func TestSystem_AppendsInstructionsInOrder(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{textResponse("ok")}}
	a := newTestAgent(t.TempDir(), fp)
	a.Instructions = []Instruction{
		{Path: "AGENTS.md", Content: "use tabs"},
		{Path: ".claude/CLAUDE.md", Content: "run go test"},
	}
	if err := a.RunTurn(context.Background(), "hi", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	want := systemPrompt + "\n\n" + instructionsPrompt +
		"\n\n<instructions path=\"AGENTS.md\">\nuse tabs\n</instructions>" +
		"\n\n<instructions path=\".claude/CLAUDE.md\">\nrun go test\n</instructions>"
	if got := fp.requests[0].System; got != want {
		t.Errorf("system =\n%s\nwant\n%s", got, want)
	}
}

func TestReset_KeepsInstructions(t *testing.T) {
	a := New(&fakeProvider{}, tool.NewRegistry())
	a.Instructions = []Instruction{{Path: "AGENTS.md", Content: "use tabs"}}
	a.Reset()
	if len(a.Instructions) != 1 || !strings.Contains(a.Snapshot().System, "use tabs") {
		t.Errorf("expected instructions to survive a reset, got %+v", a.Instructions)
	}
}
