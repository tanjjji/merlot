package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tanjjji/merlot/internal/provider/providertest"
)

// fixtures maps each shared scenario name to the Anthropic wire-format
// response its fake backend should return.
var fixtures = map[string]wireResponse{
	"plain text reply": {
		Content:    []wireContentBlock{{Type: "text", Text: "hi there"}},
		StopReason: "end_turn",
	},
	"single tool call": {
		Content: []wireContentBlock{
			{Type: "tool_use", ID: "toolu_1", Name: "Read", Input: json.RawMessage(`{"path":"foo.txt"}`)},
		},
		StopReason: "tool_use",
	},
	"max tokens truncation": {
		Content:    []wireContentBlock{{Type: "text", Text: "once upon a"}},
		StopReason: "max_tokens",
	},
}

func TestContract(t *testing.T) {
	for _, scenario := range providertest.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture, ok := fixtures[scenario.Name]
			if !ok {
				t.Fatalf("no anthropic fixture for scenario %q", scenario.Name)
			}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got wireRequest
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Errorf("server: decode request: %v", err)
				}
				if got.Model == "" {
					t.Errorf("server: request missing model")
				}
				if len(got.Messages) != len(scenario.Request.Messages) {
					t.Errorf("server: got %d messages, want %d", len(got.Messages), len(scenario.Request.Messages))
				}
				if len(scenario.Request.Tools) != len(got.Tools) {
					t.Errorf("server: got %d tools, want %d", len(got.Tools), len(scenario.Request.Tools))
				}

				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(fixture)
			}))
			defer server.Close()

			adapter := &Adapter{APIKey: "test-key", Model: "claude-test", BaseURL: server.URL}
			resp, err := adapter.Complete(context.Background(), scenario.Request)
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			providertest.AssertResponse(t, scenario, resp)
		})
	}
}
