// Package agent implements the core agentic loop: send history to the
// model, execute any requested tool calls through the permission gate,
// feed results back, repeat until the model stops or a hard iteration
// ceiling is hit.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/tool"
)

const defaultMaxIterations = 30

const systemPrompt = `You are a coding assistant with access to file and shell tools. Use them to read, search, and modify code as needed to help the user.`

// PermissionAsker is invoked by the loop when the gate returns Ask. It must
// block until the user responds and return whether the call is approved.
// The agent loop itself never touches a terminal or UI directly.
type PermissionAsker func(toolName, description string) bool

type Agent struct {
	Provider provider.Provider
	Tools    *tool.Registry
	Gate     permission.Gate
	WorkDir  string // resolves relative tool paths the same way the tools do

	History   []message.Message
	ReadFiles map[string]bool // resolved absolute paths read this session; gates Write/Edit

	MaxIterations int // hard ceiling on model round-trips per turn; <=0 uses the default

	// OnToolCall and OnToolResult, when set, are invoked around every tool
	// execution (including auto-allowed ones) so a UI can render progress.
	// They must not block: a slow or blocking implementation stalls the loop.
	OnToolCall   func(name string, input json.RawMessage)
	OnToolResult func(name string, result tool.Result)
}

func New(p provider.Provider, tools *tool.Registry, gate permission.Gate) *Agent {
	return &Agent{
		Provider:  p,
		Tools:     tools,
		Gate:      gate,
		ReadFiles: make(map[string]bool),
	}
}

func (a *Agent) maxIterations() int {
	if a.MaxIterations > 0 {
		return a.MaxIterations
	}
	return defaultMaxIterations
}

// RunTurn appends userInput to history, then drives the model/tool loop
// until the model produces a final answer (no more tool calls) or the
// iteration ceiling is reached.
func (a *Agent) RunTurn(ctx context.Context, userInput string, ask PermissionAsker) error {
	a.History = append(a.History, message.Message{
		Role:    message.RoleUser,
		Content: []message.ContentBlock{message.TextBlock{Text: userInput}},
	})

	max := a.maxIterations()
	for i := 0; i < max; i++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("agent: turn cancelled: %w", err)
		}

		resp, err := a.Provider.Complete(ctx, provider.CompleteRequest{
			System:   systemPrompt,
			Messages: a.History,
			Tools:    a.Tools.Definitions(),
		})
		if err != nil {
			return fmt.Errorf("agent: provider complete: %w", err)
		}

		a.History = append(a.History, resp.Message)

		if resp.StopReason != provider.StopToolUse {
			return nil
		}

		var results []message.ContentBlock
		for _, block := range resp.Message.Content {
			call, ok := block.(message.ToolCallBlock)
			if !ok {
				continue
			}
			results = append(results, a.executeToolCall(ctx, call, ask))
		}

		if len(results) == 0 {
			// Model claimed tool_use but sent no tool call blocks; treat
			// the turn as finished rather than looping forever on nothing.
			return nil
		}

		a.History = append(a.History, message.Message{
			Role:    message.RoleUser,
			Content: results,
		})
	}

	return fmt.Errorf("agent: hit the %d-iteration limit without finishing the turn", max)
}

func (a *Agent) executeToolCall(ctx context.Context, call message.ToolCallBlock, ask PermissionAsker) message.ContentBlock {
	finish := func(result tool.Result) message.ContentBlock {
		if a.OnToolResult != nil {
			a.OnToolResult(call.Name, result)
		}
		return message.ToolResultBlock{ToolCallID: call.ID, Content: result.Content, IsError: result.IsError}
	}

	t, ok := a.Tools.Get(call.Name)
	if !ok {
		return finish(tool.ErrorResultf("unknown tool %q", call.Name))
	}

	if a.OnToolCall != nil {
		a.OnToolCall(call.Name, call.Input)
	}

	if denied, deniedResult := a.checkReadBeforeWrite(call); denied {
		return finish(deniedResult)
	}

	decision, description, err := a.Gate.Check(call.Name, call.Input)
	if err != nil {
		return finish(tool.ErrorResultf("permission check failed: %v", err))
	}

	switch decision {
	case permission.Deny:
		return finish(tool.ErrorResultf("denied by permission rules: %s", description))
	case permission.Ask:
		if !ask(call.Name, description) {
			return finish(tool.ErrorResultf("user denied permission for this tool call"))
		}
	}

	result, err := t.Execute(ctx, call.Input)
	if err != nil {
		return finish(tool.ErrorResultf("tool execution error: %v", err))
	}

	if call.Name == "Read" && !result.IsError {
		if path := extractPath(call.Input); path != "" {
			a.ReadFiles[tool.ResolvePath(a.WorkDir, path)] = true
		}
	}

	return finish(result)
}

// checkReadBeforeWrite enforces that Write/Edit targets must have been read
// this session first, tracked in agent state (not in the tools themselves)
// per the harness's design: a tool doesn't know what's "this session".
func (a *Agent) checkReadBeforeWrite(call message.ToolCallBlock) (bool, tool.Result) {
	if call.Name != "Write" && call.Name != "Edit" {
		return false, tool.Result{}
	}
	path := extractPath(call.Input)
	if path == "" {
		return false, tool.Result{}
	}
	resolved := tool.ResolvePath(a.WorkDir, path)

	if call.Name == "Write" {
		if _, err := os.Stat(resolved); err != nil {
			return false, tool.Result{} // creating a new file needs no prior read
		}
	}

	if a.ReadFiles[resolved] {
		return false, tool.Result{}
	}

	return true, tool.ErrorResultf("%s must be read with the Read tool before it can be modified", path)
}

func extractPath(input json.RawMessage) string {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(input, &in); err != nil {
		return ""
	}
	return in.Path
}
