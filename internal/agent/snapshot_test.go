package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

func withUsage(resp provider.CompleteResponse, in, out int) provider.CompleteResponse {
	resp.Usage = Usage{InputTokens: in, OutputTokens: out}
	return resp
}

func TestSnapshot_MatchesWhatTheProviderReceives(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		toolCallResponse("call_1", "Bash", `{"command":"echo hi"}`),
		textResponse("done"),
	}}
	a := newTestAgent(t.TempDir(), fp)
	if err := a.RunTurn(context.Background(), "say hi", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	snap := a.Snapshot()
	sent := fp.requests[len(fp.requests)-1]
	if snap.System != sent.System {
		t.Errorf("system = %q, provider got %q", snap.System, sent.System)
	}
	if !reflect.DeepEqual(snap.Tools, sent.Tools) {
		t.Errorf("tools = %+v, provider got %+v", snap.Tools, sent.Tools)
	}
	if !reflect.DeepEqual(snap.Messages[:len(sent.Messages)], sent.Messages) {
		t.Errorf("snapshot messages do not start with what the provider got")
	}
	if !reflect.DeepEqual(snap.Messages, a.History) {
		t.Errorf("snapshot messages differ from the history")
	}
}

func TestSnapshot_IsACopy(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	a.History = []message.Message{text(message.RoleUser, "original")}
	a.Setup = Setup{
		Tools:        []Check{{Name: "Bash", Loaded: true}},
		Instructions: []Check{{Name: "AGENTS.md", Loaded: true}},
		Skills:       []Check{{Name: "project", Loaded: true, Items: []string{"pdf"}}},
	}

	snap := a.Snapshot()
	snap.Messages[0].Content[0] = message.TextBlock{Text: "changed"}
	snap.Messages[0].Role = message.RoleAssistant
	snap.Setup.Tools[0].Loaded = false
	snap.Setup.Instructions[0].Loaded = false
	snap.Setup.Skills[0].Loaded = false
	snap.Setup.Skills[0].Items[0] = "changed"

	if got := a.History[0]; got.Text() != "original" || got.Role != message.RoleUser {
		t.Errorf("history changed through the snapshot: %+v", got)
	}
	if !a.Setup.Tools[0].Loaded || !a.Setup.Instructions[0].Loaded || !a.Setup.Skills[0].Loaded || a.Setup.Skills[0].Items[0] != "pdf" {
		t.Errorf("setup changed through the snapshot: %+v", a.Setup)
	}
}

func TestUsage_IsRecordedPerRequestAndSummedForTheSession(t *testing.T) {
	fp := &fakeProvider{responses: []provider.CompleteResponse{
		withUsage(toolCallResponse("call_1", "Bash", `{"command":"true"}`), 100, 10),
		withUsage(textResponse("done"), 130, 5),
	}}
	a := newTestAgent(t.TempDir(), fp)
	var reported []Usage
	a.OnUsage = func(session Usage) { reported = append(reported, session) }

	if err := a.RunTurn(context.Background(), "go", alwaysApprove); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	want := []Usage{{InputTokens: 100, OutputTokens: 10}, {InputTokens: 230, OutputTokens: 15}}
	if !reflect.DeepEqual(reported, want) {
		t.Errorf("OnUsage got %+v, want %+v", reported, want)
	}
	snap := a.Snapshot()
	if snap.LastUsage != (Usage{InputTokens: 130, OutputTokens: 5}) {
		t.Errorf("last usage = %+v", snap.LastUsage)
	}
	if snap.SessionUsage != want[1] {
		t.Errorf("session usage = %+v, want %+v", snap.SessionUsage, want[1])
	}
	if snap.LastUsageMessages != len(a.History) {
		t.Errorf("last usage covers %d messages, history has %d", snap.LastUsageMessages, len(a.History))
	}
}

func text(role message.Role, s string) message.Message {
	return message.Message{Role: role, Content: []message.ContentBlock{message.TextBlock{Text: s}}}
}

func TestBreakdown_EstimatesWhenNothingWasReported(t *testing.T) {
	snap := Snapshot{
		System: strings.Repeat("s", 8),
		Tools:  []provider.ToolDefinition{{Name: "Bash", Description: "desc", InputSchema: json.RawMessage(`{}`)}},
		Messages: []message.Message{
			text(message.RoleUser, strings.Repeat("u", 10)),
			{Role: message.RoleAssistant, Content: []message.ContentBlock{
				message.TextBlock{Text: "ok"},
				message.ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`)},
			}},
			{Role: message.RoleUser, Content: []message.ContentBlock{
				message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: strings.Repeat("r", 40)},
			}},
		},
	}

	b := snap.Breakdown()
	checks := map[string][2]Size{
		"system":         {b.System, {Items: 1, Chars: 8, Tokens: 2}},
		"tools":          {b.Tools, {Items: 1, Chars: 10, Tokens: 3}},
		"user text":      {b.UserText, {Items: 1, Chars: 10, Tokens: 3}},
		"assistant text": {b.AssistantText, {Items: 1, Chars: 2, Tokens: 1}},
		"tool calls":     {b.ToolCalls, {Items: 1, Chars: 20, Tokens: 5}},
		"tool results":   {b.ToolResults, {Items: 1, Chars: 40, Tokens: 10}},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %+v, want %+v", name, c[0], c[1])
		}
	}
	if b.Reported != 0 {
		t.Errorf("reported = %d, want 0", b.Reported)
	}
	if b.Total.Chars != 90 || b.Total.Tokens != 24 {
		t.Errorf("total = %+v", b.Total)
	}
}

func TestBreakdown_SplitsReportedTokensAndEstimatesWhatCameAfter(t *testing.T) {
	snap := Snapshot{
		Messages: []message.Message{
			text(message.RoleUser, strings.Repeat("u", 100)),
			text(message.RoleAssistant, strings.Repeat("a", 300)),
			text(message.RoleUser, strings.Repeat("n", 40)),
		},
		LastUsage:         Usage{InputTokens: 90, OutputTokens: 10},
		LastUsageMessages: 2,
	}

	b := snap.Breakdown()
	if b.Reported != 100 {
		t.Errorf("reported = %d, want 100", b.Reported)
	}
	if b.UserText.Tokens != 25+10 {
		t.Errorf("user text tokens = %d, want 35", b.UserText.Tokens)
	}
	if b.AssistantText.Tokens != 75 {
		t.Errorf("assistant text tokens = %d, want 75", b.AssistantText.Tokens)
	}
	if b.Total.Tokens != 110 {
		t.Errorf("total tokens = %d, want 110", b.Total.Tokens)
	}
}

func TestBreakdown_ReportedTokensAreFullyAllocated(t *testing.T) {
	snap := Snapshot{
		System: "abc",
		Messages: []message.Message{
			text(message.RoleUser, "abcd"),
			text(message.RoleAssistant, "abcdefg"),
		},
		LastUsage:         Usage{InputTokens: 7, OutputTokens: 3},
		LastUsageMessages: 2,
	}

	b := snap.Breakdown()
	if sum := b.System.Tokens + b.UserText.Tokens + b.AssistantText.Tokens; sum != 10 || b.Total.Tokens != 10 {
		t.Errorf("sections sum to %d and total is %d, want both 10", sum, b.Total.Tokens)
	}
}

func TestBreakdown_SeparatesInstructionsFromTheSystemPrompt(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	a.Instructions = []Instruction{
		{Path: "AGENTS.md", Content: strings.Repeat("a", 40)},
		{Path: "CLAUDE.md", Content: strings.Repeat("c", 20)},
	}

	snap := a.Snapshot()
	if !reflect.DeepEqual(snap.Instructions, a.Instructions) {
		t.Errorf("snapshot instructions = %+v", snap.Instructions)
	}
	b := snap.Breakdown()
	if b.Instructions.Items != 2 || b.Instructions.Chars != 60 || b.Instructions.Tokens != 15 {
		t.Errorf("instructions = %+v, want 2 items, 60 chars, 15 tokens", b.Instructions)
	}
	if want := len(snap.System) - 60; b.System.Items != 1 || b.System.Chars != want {
		t.Errorf("system = %+v, want 1 item and %d chars", b.System, want)
	}
	if b.Total.Chars != len(snap.System)+b.Tools.Chars {
		t.Errorf("total chars = %d, want the full system prompt plus tools", b.Total.Chars)
	}
}

func TestBreakdown_SeparatesSkillsFromTheSystemPrompt(t *testing.T) {
	a := newTestAgent(t.TempDir(), &fakeProvider{})
	a.Instructions = []Instruction{{Path: "AGENTS.md", Content: strings.Repeat("a", 40)}}
	a.Skills = []Skill{
		{Name: "pdf", Description: strings.Repeat("p", 17)},
		{Name: "review", Description: strings.Repeat("r", 14)},
	}

	snap := a.Snapshot()
	if !reflect.DeepEqual(snap.Skills, a.Skills) {
		t.Errorf("snapshot skills = %+v", snap.Skills)
	}
	b := snap.Breakdown()
	if b.Skills.Items != 2 || b.Skills.Chars != 40 || b.Skills.Tokens != 10 {
		t.Errorf("skills = %+v, want 2 items, 40 chars, 10 tokens", b.Skills)
	}
	if b.Instructions.Chars != 40 {
		t.Errorf("instructions = %+v, want 40 chars", b.Instructions)
	}
	if want := len(snap.System) - 80; b.System.Chars != want {
		t.Errorf("system = %+v, want %d chars", b.System, want)
	}
	if b.Total.Chars != len(snap.System)+b.Tools.Chars {
		t.Errorf("total chars = %d, want the full system prompt plus tools", b.Total.Chars)
	}
}

func TestSave_WritesTheContextAsNeutralJSON(t *testing.T) {
	snap := Snapshot{
		System: "be <nice> & brief",
		Tools:  []provider.ToolDefinition{{Name: "Bash", Description: "run", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []message.Message{
			text(message.RoleUser, "hi"),
			{Role: message.RoleAssistant, Content: []message.ContentBlock{
				message.ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":`), Signature: "sig"},
			}},
			{Role: message.RoleUser, Content: []message.ContentBlock{
				message.ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "", IsError: true},
			}},
		},
		LastUsage:    Usage{InputTokens: 5, OutputTokens: 1},
		SessionUsage: Usage{InputTokens: 50, OutputTokens: 10},
	}
	path := filepath.Join(t.TempDir(), "context.json")

	if err := snap.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file mode = %o, want 600", perm)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "be <nice> & brief") {
		t.Errorf("expected HTML characters to be written as-is:\n%s", raw)
	}

	var got struct {
		System string `json:"system"`
		Tools  []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"input_schema"`
		} `json:"tools"`
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
		Usage struct {
			LastRequest map[string]int `json:"last_request"`
			Session     map[string]int `json:"session"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("saved file is not valid JSON: %v", err)
	}
	if len(got.Tools) != 1 || got.Tools[0].InputSchema["type"] != "object" {
		t.Errorf("tools = %+v", got.Tools)
	}
	if len(got.Messages) != 3 {
		t.Fatalf("got %d messages, want 3", len(got.Messages))
	}
	call := got.Messages[1].Content[0]
	if _, ok := call["input"]; ok || call["type"] != "tool_call" || call["input_raw"] != `{"command":` || call["signature"] != "sig" {
		t.Errorf("tool call = %+v", call)
	}
	result := got.Messages[2].Content[0]
	if result["type"] != "tool_result" || result["content"] != "" || result["is_error"] != true {
		t.Errorf("tool result = %+v", result)
	}
	if got.Usage.LastRequest["input_tokens"] != 5 || got.Usage.Session["output_tokens"] != 10 {
		t.Errorf("usage = %+v", got.Usage)
	}
}
