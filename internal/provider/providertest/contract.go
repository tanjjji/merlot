// Package providertest holds a shared table of scenarios used to test every
// provider.Provider adapter against the same expected canonical output,
// proving the abstraction doesn't leak wire-format details.
package providertest

import (
	"encoding/json"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

// ExpectedToolCall describes a tool call the adapter's parsed response
// should contain. ID is intentionally not compared: it's backend-assigned.
type ExpectedToolCall struct {
	Name  string
	Input string // expected JSON, compared structurally
}

// Scenario is one logical exchange, expressed as a canonical request plus
// the canonical response every conforming adapter must produce when its
// backend replies with the equivalent wire-format message.
type Scenario struct {
	Name         string
	Request      provider.CompleteRequest
	WantStop     provider.StopReason
	WantText     string
	WantToolCall *ExpectedToolCall
}

// Scenarios is the shared contract every adapter test builds fixtures for.
var Scenarios = []Scenario{
	{
		Name: "plain text reply",
		Request: provider.CompleteRequest{
			System: "You are a helpful assistant.",
			Messages: []message.Message{
				{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "hello"}}},
			},
		},
		WantStop: provider.StopEndTurn,
		WantText: "hi there",
	},
	{
		Name: "single tool call",
		Request: provider.CompleteRequest{
			System: "You are a helpful assistant.",
			Messages: []message.Message{
				{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "read foo.txt"}}},
			},
			Tools: []provider.ToolDefinition{
				{Name: "Read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
			},
		},
		WantStop:     provider.StopToolUse,
		WantToolCall: &ExpectedToolCall{Name: "Read", Input: `{"path":"foo.txt"}`},
	},
	{
		Name: "max tokens truncation",
		Request: provider.CompleteRequest{
			Messages: []message.Message{
				{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "write a novel"}}},
			},
		},
		WantStop: provider.StopMaxTokens,
		WantText: "once upon a",
	},
}

// AssertResponse checks got against the scenario's expectations.
func AssertResponse(t *testing.T, scenario Scenario, got provider.CompleteResponse) {
	t.Helper()

	if got.StopReason != scenario.WantStop {
		t.Errorf("%s: stop reason = %q, want %q", scenario.Name, got.StopReason, scenario.WantStop)
	}

	if scenario.WantText != "" {
		if text := got.Message.Text(); text != scenario.WantText {
			t.Errorf("%s: text = %q, want %q", scenario.Name, text, scenario.WantText)
		}
	}

	if scenario.WantToolCall != nil {
		var call *message.ToolCallBlock
		for _, b := range got.Message.Content {
			if tc, ok := b.(message.ToolCallBlock); ok {
				call = &tc
				break
			}
		}
		if call == nil {
			t.Fatalf("%s: expected a tool call, got none (content: %#v)", scenario.Name, got.Message.Content)
		}
		if call.Name != scenario.WantToolCall.Name {
			t.Errorf("%s: tool call name = %q, want %q", scenario.Name, call.Name, scenario.WantToolCall.Name)
		}
		var gotInput, wantInput any
		if err := json.Unmarshal(call.Input, &gotInput); err != nil {
			t.Fatalf("%s: tool call input not valid JSON: %v", scenario.Name, err)
		}
		if err := json.Unmarshal([]byte(scenario.WantToolCall.Input), &wantInput); err != nil {
			t.Fatalf("%s: bad test fixture input: %v", scenario.Name, err)
		}
		gotJSON, _ := json.Marshal(gotInput)
		wantJSON, _ := json.Marshal(wantInput)
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("%s: tool call input = %s, want %s", scenario.Name, gotJSON, wantJSON)
		}
	}
}
