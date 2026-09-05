package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/tool"
)

// fakeProvider replays a scripted sequence of responses, one per call to
// Complete, so tests can drive the loop through specific tool-call
// sequences without a real model.
type fakeProvider struct {
	responses []provider.CompleteResponse
	calls     int
	lastReq   provider.CompleteRequest
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Capabilities() provider.Capabilities {
	return provider.Capabilities{}
}
func (f *fakeProvider) Complete(ctx context.Context, req provider.CompleteRequest) (provider.CompleteResponse, error) {
	f.lastReq = req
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

func alwaysApprove(toolName, description string) bool { return true }
func alwaysDeny(toolName, description string) bool    { return false }

func newTestAgent(t *testing.T, dir string, p provider.Provider, gate permission.Gate) *Agent {
	t.Helper()
	registry := tool.NewRegistry()
	registry.Register(&tool.ReadTool{WorkDir: dir})
	registry.Register(&tool.WriteTool{WorkDir: dir})
	registry.Register(&tool.EditTool{WorkDir: dir})
	registry.Register(&tool.BashTool{WorkDir: dir})
	registry.Register(&tool.GrepTool{WorkDir: dir})
	registry.Register(&tool.GlobTool{WorkDir: dir})

	a := New(p, registry, gate)
	a.WorkDir = dir
	return a
}

func TestRunTurn_TextOnlyReply(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{textResponse("hello there")}}
	a := newTestAgent(t, t.TempDir(), fp, permission.NewRuleGate(permission.DefaultRules))

	if err := a.RunTurn(context.Background(), "hi", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if fp.calls != 1 {
		t.Errorf("expected 1 provider call, got %d", fp.calls)
	}
	last := a.History[len(a.History)-1]
	if last.Text() != "hello there" {
		t.Errorf("final message = %q, want %q", last.Text(), "hello there")
	}
}

func TestRunTurn_ReadThenReply(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "foo.txt"), []byte("contents"), 0o644)

	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Read", `{"path":"foo.txt"}`),
		textResponse("the file says contents"),
	}}

	registry := tool.NewRegistry()
	registry.Register(&tool.ReadTool{WorkDir: dir})
	a := New(fp, registry, permission.NewRuleGate(permission.DefaultRules))
	a.WorkDir = dir

	if err := a.RunTurn(context.Background(), "read foo.txt", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if fp.calls != 2 {
		t.Errorf("expected 2 provider calls, got %d", fp.calls)
	}
	if !a.ReadFiles[filepath.Join(dir, "foo.txt")] {
		t.Errorf("expected foo.txt to be tracked as read, got %v", a.ReadFiles)
	}
}

func TestRunTurn_AskGateInvokesAsker(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "foo.txt"), []byte("old"), 0o644)

	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Read", `{"path":"foo.txt"}`),
		toolCallResponse("call_2", "Edit", `{"path":"foo.txt","old_string":"old","new_string":"new"}`),
		textResponse("done"),
	}}
	a := newTestAgent(t, dir, fp, permission.NewRuleGate(permission.DefaultRules))

	var asked []string
	asker := func(toolName, description string) bool {
		asked = append(asked, toolName)
		return true
	}

	if err := a.RunTurn(context.Background(), "edit foo.txt", asker); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	if len(asked) != 1 || asked[0] != "Edit" {
		t.Errorf("expected exactly one Ask for Edit, got %v", asked)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "foo.txt"))
	if string(data) != "new" {
		t.Errorf("file content = %q, want %q", data, "new")
	}
}

func TestRunTurn_DeniedPermissionStopsToolButContinuesTurn(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "foo.txt"), []byte("old"), 0o644)

	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Read", `{"path":"foo.txt"}`),
		toolCallResponse("call_2", "Edit", `{"path":"foo.txt","old_string":"old","new_string":"new"}`),
		textResponse("ok, I won't edit it"),
	}}
	a := newTestAgent(t, dir, fp, permission.NewRuleGate(permission.DefaultRules))

	if err := a.RunTurn(context.Background(), "edit foo.txt", alwaysDeny); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "foo.txt"))
	if string(data) != "old" {
		t.Errorf("file should be unchanged, got %q", data)
	}

	// The denial should have been reported back as a tool result the model
	// could see, not silently swallowed.
	foundDenial := false
	for _, m := range a.History {
		for _, b := range m.Content {
			if tr, ok := b.(message.ToolResultBlock); ok && tr.ToolCallID == "call_2" {
				if !tr.IsError {
					t.Errorf("expected denied tool result to be marked IsError")
				}
				foundDenial = true
			}
		}
	}
	if !foundDenial {
		t.Error("expected a tool result for the denied call in history")
	}
}

func TestRunTurn_WriteRequiresPriorRead(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "foo.txt"), []byte("old"), 0o644)

	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Write", `{"path":"foo.txt","content":"new"}`),
		textResponse("done"),
	}}
	a := newTestAgent(t, dir, fp, permission.NewRuleGate(permission.DefaultRules))

	if err := a.RunTurn(context.Background(), "overwrite foo.txt", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "foo.txt"))
	if string(data) != "old" {
		t.Errorf("expected write to be blocked without a prior read, file = %q", data)
	}
}

func TestRunTurn_WriteAllowedForNewFile(t *testing.T) {
	dir := t.TempDir()

	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Write", `{"path":"brand_new.txt","content":"hi"}`),
		textResponse("done"),
	}}
	a := newTestAgent(t, dir, fp, permission.NewRuleGate(permission.DefaultRules))

	if err := a.RunTurn(context.Background(), "create brand_new.txt", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "brand_new.txt"))
	if err != nil {
		t.Fatalf("expected new file to be created: %v", err)
	}
	if string(data) != "hi" {
		t.Errorf("content = %q, want %q", data, "hi")
	}
}

func TestRunTurn_HitsIterationCeiling(t *testing.T) {
	var responses []provider.CompleteResponse
	for i := 0; i < 10; i++ {
		responses = append(responses, toolCallResponse("call", "Read", `{"path":"nope.txt"}`))
	}
	fp := &fakeProvider{responses: responses}
	a := newTestAgent(t, t.TempDir(), fp, permission.NewRuleGate(permission.DefaultRules))
	a.MaxIterations = 3

	err := a.RunTurn(context.Background(), "loop forever", alwaysApprove)
	if err == nil {
		t.Fatal("expected an error from hitting the iteration ceiling")
	}
	if fp.calls != 3 {
		t.Errorf("expected exactly 3 provider calls (the ceiling), got %d", fp.calls)
	}
}

func TestRunTurn_UnknownToolReturnsErrorResultNotCrash(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "DoesNotExist", `{}`),
		textResponse("ok"),
	}}
	a := newTestAgent(t, t.TempDir(), fp, permission.NewRuleGate(permission.DefaultRules))

	if err := a.RunTurn(context.Background(), "do something", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
}

func TestRunTurn_ContextCancellationStopsLoop(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Read", `{"path":"nope.txt"}`),
	}}
	a := newTestAgent(t, t.TempDir(), fp, permission.NewRuleGate(permission.DefaultRules))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := a.RunTurn(ctx, "hi", alwaysApprove)
	if err == nil {
		t.Fatal("expected an error from a cancelled context")
	}
}
