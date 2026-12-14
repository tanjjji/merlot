package openaicompat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tanjjji/merlot/internal/provider/providertest"
)

var fixtures = map[string]wireResponse{
	"plain text reply": {
		Choices: []wireChoice{{
			Message:      wireMessage{Role: "assistant", Content: "hi there"},
			FinishReason: "stop",
		}},
	},
	"single tool call": {
		Choices: []wireChoice{{
			Message: wireMessage{
				Role: "assistant",
				ToolCalls: []wireToolCall{
					{ID: "call_1", Type: "function", Function: wireFunctionCall{Name: "Bash", Arguments: `{"command":"ls"}`}},
				},
			},
			FinishReason: "tool_calls",
		}},
	},
	"max tokens truncation": {
		Choices: []wireChoice{{
			Message:      wireMessage{Role: "assistant", Content: "once upon a"},
			FinishReason: "length",
		}},
	},
	"reports token usage": {
		Choices: []wireChoice{{
			Message:      wireMessage{Role: "assistant", Content: "small"},
			FinishReason: "stop",
		}},
		Usage: wireUsage{PromptTokens: 150, CompletionTokens: 30},
	},
}

func TestContract(t *testing.T) {
	for _, scenario := range providertest.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture, ok := fixtures[scenario.Name]
			if !ok {
				t.Fatalf("no openaicompat fixture for scenario %q", scenario.Name)
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got wireRequest
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Errorf("server: decode request: %v", err)
				}
				if got.Model == "" {
					t.Errorf("server: request missing model")
				}
				if len(scenario.Request.Tools) != len(got.Tools) {
					t.Errorf("server: got %d tools, want %d", len(got.Tools), len(scenario.Request.Tools))
				}

				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(fixture)
			}))
			defer server.Close()

			adapter := &Adapter{Model: "llama-test", BaseURL: server.URL}
			resp, err := adapter.Complete(context.Background(), scenario.Request)
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			providertest.AssertResponse(t, scenario, resp)
		})
	}
}
