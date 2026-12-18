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
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/tool"
)

func TestEndToEnd_AdapterBashAndAsk(t *testing.T) {
	dir := t.TempDir()

	turn := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		w.Header().Set("Content-Type", "application/json")
		if turn == 1 {
			json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{
					{"type": "tool_use", "id": "call_1", "name": "Bash", "input": map[string]string{"command": "printf 'hello world' > greeting.txt"}},
				},
				"stop_reason": "tool_use",
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"content":     []map[string]any{{"type": "text", "text": "wrote the greeting"}},
			"stop_reason": "end_turn",
		})
	}))
	defer server.Close()

	registry := tool.NewRegistry()
	registry.Register(&tool.BashTool{WorkDir: dir})
	a := agent.New(&anthropic.Adapter{BaseURL: server.URL, Model: "test-model"}, registry)

	var toolCalls []string
	a.OnToolCall = func(name string, _ json.RawMessage) { toolCalls = append(toolCalls, name) }

	var asked []string
	asker := func(req agent.PermissionRequest) agent.Decision {
		asked = append(asked, req.Tool)
		return agent.AllowOnce
	}

	if err := a.RunTurn(context.Background(), "write greeting.txt", asker); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if len(toolCalls) != 1 || toolCalls[0] != "Bash" {
		t.Errorf("tool calls = %v, want [Bash]", toolCalls)
	}
	if len(asked) != 1 || asked[0] != "Bash" {
		t.Errorf("asks = %v, want [Bash]", asked)
	}
	data, err := os.ReadFile(filepath.Join(dir, "greeting.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello world" {
		t.Errorf("file content = %q, want %q", data, "hello world")
	}
	if last := a.History[len(a.History)-1]; last.Text() != "wrote the greeting" {
		t.Errorf("final reply = %q, want %q", last.Text(), "wrote the greeting")
	}
}
