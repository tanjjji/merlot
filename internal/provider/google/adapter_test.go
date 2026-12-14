package google

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/provider/providertest"
)

var fixtures = map[string]wireResponse{
	"plain text reply": {
		Candidates: []wireCandidate{{
			Content:      wireContent{Role: "model", Parts: []wirePart{{Text: "hi there"}}},
			FinishReason: "STOP",
		}},
	},
	// Gemini reports STOP even when it calls a function.
	"single tool call": {
		Candidates: []wireCandidate{{
			Content: wireContent{Role: "model", Parts: []wirePart{{
				FunctionCall:     &wireFunctionCall{ID: "call_1", Name: "Bash", Args: json.RawMessage(`{"command":"ls"}`)},
				ThoughtSignature: "sig-1",
			}}},
			FinishReason: "STOP",
		}},
	},
	"max tokens truncation": {
		Candidates: []wireCandidate{{
			Content:      wireContent{Role: "model", Parts: []wirePart{{Text: "once upon a"}}},
			FinishReason: "MAX_TOKENS",
		}},
	},
	"reports token usage": {
		Candidates: []wireCandidate{{
			Content:      wireContent{Role: "model", Parts: []wirePart{{Text: "small"}}},
			FinishReason: "STOP",
		}},
		UsageMetadata: wireUsageMetadata{PromptTokenCount: 140, ToolUsePromptTokenCount: 10, CandidatesTokenCount: 20, ThoughtsTokenCount: 10},
	},
}

func serve(t *testing.T, status int, body any, inspect func(r *http.Request, raw []byte)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("server: read request: %v", err)
		}
		if inspect != nil {
			inspect(r, raw)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestContract(t *testing.T) {
	for _, scenario := range providertest.Scenarios {
		t.Run(scenario.Name, func(t *testing.T) {
			fixture, ok := fixtures[scenario.Name]
			if !ok {
				t.Fatalf("no google fixture for scenario %q", scenario.Name)
			}

			server := serve(t, http.StatusOK, fixture, func(r *http.Request, raw []byte) {
				var got wireRequest
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Errorf("server: decode request: %v", err)
				}
				gotTools := 0
				for _, tl := range got.Tools {
					gotTools += len(tl.FunctionDeclarations)
				}
				if gotTools != len(scenario.Request.Tools) {
					t.Errorf("server: got %d function declarations, want %d", gotTools, len(scenario.Request.Tools))
				}
			})

			adapter := &Adapter{Model: "gemini-test", BaseURL: server.URL}
			resp, err := adapter.Complete(context.Background(), scenario.Request)
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			providertest.AssertResponse(t, scenario, resp)
		})
	}
}

func TestResponseKeepsSignatures(t *testing.T) {
	server := serve(t, http.StatusOK, wireResponse{Candidates: []wireCandidate{{
		Content: wireContent{Role: "model", Parts: []wirePart{
			{Thought: true, Text: "thinking out loud"},
			{Text: "running it", ThoughtSignature: "sig-text"},
			{FunctionCall: &wireFunctionCall{ID: "a", Name: "Bash", Args: json.RawMessage(`{"command":"ls"}`)}, ThoughtSignature: "sig-a"},
			{FunctionCall: &wireFunctionCall{ID: "b", Name: "Bash"}},
		}},
		FinishReason: "STOP",
	}}}, nil)

	adapter := &Adapter{Model: "gemini-test", BaseURL: server.URL}
	resp, err := adapter.Complete(context.Background(), provider.CompleteRequest{})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	want := []message.ContentBlock{
		message.TextBlock{Text: "running it", Signature: "sig-text"},
		message.ToolCallBlock{ID: "a", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Signature: "sig-a"},
		message.ToolCallBlock{ID: "b", Name: "Bash", Input: json.RawMessage(`{}`)},
	}
	if len(resp.Message.Content) != len(want) {
		t.Fatalf("got %d blocks, want %d: %#v", len(resp.Message.Content), len(want), resp.Message.Content)
	}
	for i := range want {
		gotJSON, _ := json.Marshal(resp.Message.Content[i])
		wantJSON, _ := json.Marshal(want[i])
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("block %d = %s, want %s", i, gotJSON, wantJSON)
		}
	}
	if resp.StopReason != provider.StopToolUse {
		t.Errorf("stop reason = %q, want %q", resp.StopReason, provider.StopToolUse)
	}
}

func TestRequestShape(t *testing.T) {
	req := provider.CompleteRequest{
		System: "be brief",
		Messages: []message.Message{
			{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "list and count"}}},
			{Role: message.RoleAssistant, Content: []message.ContentBlock{
				message.TextBlock{Text: "on it", Signature: "sig-text"},
				message.ToolCallBlock{ID: "a", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Signature: "sig-a"},
				message.ToolCallBlock{ID: "b", Name: "Bash", Input: json.RawMessage(`{"command":"wc"}`)},
			}},
			{Role: message.RoleUser, Content: []message.ContentBlock{
				message.ToolResultBlock{ToolCallID: "a", Name: "Bash", Content: "x.go"},
				message.ToolResultBlock{ToolCallID: "b", Name: "Bash", Content: "boom", IsError: true},
			}},
			{Role: message.RoleAssistant},
		},
		Tools: []provider.ToolDefinition{
			{Name: "Bash", Description: "Run a shell command", InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}},"additionalProperties":false}`)},
		},
	}

	var gotPath, gotKey string
	var got map[string]any
	server := serve(t, http.StatusOK, fixtures["plain text reply"], func(r *http.Request, raw []byte) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-goog-api-key")
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("server: decode request: %v", err)
		}
	})

	adapter := &Adapter{Model: "models/gemini-test", BaseURL: server.URL + "/v1beta", APIKey: "secret"}
	if _, err := adapter.Complete(context.Background(), req); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	if gotPath != "/v1beta/models/gemini-test:generateContent" {
		t.Errorf("path = %q", gotPath)
	}
	if gotKey != "secret" {
		t.Errorf("x-goog-api-key = %q", gotKey)
	}

	want := `{
		"systemInstruction": {"parts": [{"text": "be brief"}]},
		"contents": [
			{"role": "user", "parts": [{"text": "list and count"}]},
			{"role": "model", "parts": [
				{"text": "on it", "thoughtSignature": "sig-text"},
				{"functionCall": {"id": "a", "name": "Bash", "args": {"command": "ls"}}, "thoughtSignature": "sig-a"},
				{"functionCall": {"id": "b", "name": "Bash", "args": {"command": "wc"}}}
			]},
			{"role": "user", "parts": [
				{"functionResponse": {"id": "a", "name": "Bash", "response": {"output": "x.go"}}},
				{"functionResponse": {"id": "b", "name": "Bash", "response": {"error": "boom"}}}
			]}
		],
		"tools": [{"functionDeclarations": [{
			"name": "Bash",
			"description": "Run a shell command",
			"parametersJsonSchema": {"type": "object", "properties": {"command": {"type": "string"}}, "additionalProperties": false}
		}]}]
	}`
	var wantAny map[string]any
	if err := json.Unmarshal([]byte(want), &wantAny); err != nil {
		t.Fatalf("bad fixture: %v", err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(wantAny)
	if string(gotJSON) != string(wantJSON) {
		t.Errorf("request body:\n got %s\nwant %s", gotJSON, wantJSON)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    any
		wantErr string
	}{
		{
			name:    "api error",
			status:  http.StatusBadRequest,
			body:    wireResponse{Error: &wireError{Code: 400, Status: "INVALID_ARGUMENT", Message: "missing a thought_signature"}},
			wantErr: "INVALID_ARGUMENT",
		},
		{
			name:    "blocked prompt",
			status:  http.StatusOK,
			body:    wireResponse{PromptFeedback: &wirePromptFeedback{BlockReason: "SAFETY"}},
			wantErr: "prompt blocked (SAFETY)",
		},
		{
			name:   "empty candidate with abnormal finish",
			status: http.StatusOK,
			body: wireResponse{Candidates: []wireCandidate{{
				FinishReason:  "MALFORMED_FUNCTION_CALL",
				FinishMessage: "bad args",
			}}},
			wantErr: "MALFORMED_FUNCTION_CALL",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := serve(t, tc.status, tc.body, nil)
			adapter := &Adapter{Model: "gemini-test", BaseURL: server.URL}
			_, err := adapter.Complete(context.Background(), provider.CompleteRequest{})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}
