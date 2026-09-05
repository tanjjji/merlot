package agent_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/tool"
)

// TestEndToEnd_RealAdapterRealToolsRealGate drives the full non-TUI stack:
// a real Anthropic-wire-format HTTP call (against a fake server standing in
// for the model), the real tool registry, and the real permission gate.
// It exists to prove the layers actually compose, not just that each one
// works in isolation.
func TestEndToEnd_RealAdapterRealToolsRealGate(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "greeting.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Scripted model turns: first read the file, then edit it (which will
	// require a permission Ask), then answer.
	turn := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		switch turn {
		case 1:
			json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{
					{"type": "tool_use", "id": "call_1", "name": "Read", "input": map[string]string{"path": "greeting.txt"}},
				},
				"stop_reason": "tool_use",
			})
		case 2:
			json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{
					{"type": "tool_use", "id": "call_2", "name": "Edit", "input": map[string]string{
						"path": "greeting.txt", "old_string": "hello", "new_string": "hello world",
					}},
				},
				"stop_reason": "tool_use",
			})
		default:
			json.NewEncoder(w).Encode(map[string]any{
				"content":     []map[string]any{{"type": "text", "text": "updated the greeting"}},
				"stop_reason": "end_turn",
			})
		}
	}))
	defer server.Close()

	adapter := &anthropic.Adapter{APIKey: "test", Model: "claude-test", BaseURL: server.URL}

	registry := tool.NewRegistry()
	registry.Register(&tool.ReadTool{WorkDir: dir})
	registry.Register(&tool.WriteTool{WorkDir: dir})
	registry.Register(&tool.EditTool{WorkDir: dir})

	a := agent.New(adapter, registry, permission.NewRuleGate(permission.DefaultRules))
	a.WorkDir = dir

	var toolCalls []string
	a.OnToolCall = func(name string, _ json.RawMessage) { toolCalls = append(toolCalls, name) }

	var asked []string
	asker := func(toolName, description string) bool {
		asked = append(asked, toolName)
		return true // approve everything for this test
	}

	if err := a.RunTurn(context.Background(), "add ' world' to greeting.txt", asker); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if got, want := toolCalls, []string{"Read", "Edit"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("tool calls = %v, want %v", got, want)
	}
	if len(asked) != 1 || asked[0] != "Edit" {
		t.Errorf("expected exactly one permission ask for Edit, got %v", asked)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello world" {
		t.Errorf("file content = %q, want %q", data, "hello world")
	}

	last := a.History[len(a.History)-1]
	if last.Text() != "updated the greeting" {
		t.Errorf("final reply = %q, want %q", last.Text(), "updated the greeting")
	}
}
