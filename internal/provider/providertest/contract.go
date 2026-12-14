package providertest

import (
	"encoding/json"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

type ExpectedToolCall struct {
	Name  string
	Input string
}

type Scenario struct {
	Name         string
	Request      provider.CompleteRequest
	WantStop     provider.StopReason
	WantText     string
	WantToolCall *ExpectedToolCall
	WantUsage    provider.Usage
}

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
				{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "list files"}}},
			},
			Tools: []provider.ToolDefinition{
				{Name: "Bash", Description: "Run a shell command", InputSchema: json.RawMessage(`{"type":"object","properties":{"command":{"type":"string"}}}`)},
			},
		},
		WantStop:     provider.StopToolUse,
		WantToolCall: &ExpectedToolCall{Name: "Bash", Input: `{"command":"ls"}`},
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
	{
		Name: "reports token usage",
		Request: provider.CompleteRequest{
			Messages: []message.Message{
				{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "how big was this?"}}},
			},
		},
		WantStop:  provider.StopEndTurn,
		WantText:  "small",
		WantUsage: provider.Usage{InputTokens: 150, OutputTokens: 30},
	},
}

func AssertResponse(t *testing.T, scenario Scenario, got provider.CompleteResponse) {
	t.Helper()

	if got.StopReason != scenario.WantStop {
		t.Errorf("%s: stop reason = %q, want %q", scenario.Name, got.StopReason, scenario.WantStop)
	}

	if got.Usage != scenario.WantUsage {
		t.Errorf("%s: usage = %+v, want %+v", scenario.Name, got.Usage, scenario.WantUsage)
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
