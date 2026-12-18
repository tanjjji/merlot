package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/tanjjji/merlot/internal/instructions"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/skills"
	"github.com/tanjjji/merlot/internal/tool"
)

const defaultMaxIterations = 30

const (
	DeniedResult      = "user denied permission for this tool call"
	InterruptedResult = "merlot exited before this tool call finished"
)

const systemPrompt = `You are a coding assistant with access to a shell tool. Use it to read, search, and modify code as needed to help the user.`

const instructionsPrompt = `# Project instructions

The files below come from the root of the project you are working in. They describe its conventions and rules: follow them, and prefer them over your defaults when they conflict.`

const skillsPrompt = `# Skills

Skills are packaged instructions for specific tasks. When a task matches one of the descriptions below, call the Skill tool with that skill's name before you start, then follow the instructions it returns.`

type Usage = provider.Usage

type Instruction = instructions.File

type Skill = skills.Skill

type Recorder interface {
	Record(m message.Message, usage *Usage) error
}

type Agent struct {
	Provider provider.Provider
	Tools    *tool.Registry
	History  []message.Message

	Instructions []Instruction
	Skills       []Skill
	Setup        Setup

	Recorder Recorder
	Policy   *Policy

	MaxIterations int

	// OnAssistantText receives the text of every model response that has
	// any, including the ones that also call tools.
	OnAssistantText func(text string)
	OnToolCall      func(name string, input json.RawMessage)
	OnToolResult    func(name string, result tool.Result)
	OnUsage         func(session Usage)

	lastUsage      Usage
	lastUsageCover int
	sessionUsage   Usage
	recordErr      error
}

func New(p provider.Provider, tools *tool.Registry) *Agent {
	return &Agent{Provider: p, Tools: tools}
}

func (a *Agent) Reset() {
	a.History = nil
	a.lastUsage = Usage{}
	a.lastUsageCover = 0
	a.recordErr = nil
}

func (a *Agent) policy() *Policy {
	if a.Policy == nil {
		a.Policy = NewPolicy(nil)
	}
	return a.Policy
}

func (a *Agent) NewSession() {
	a.Reset()
	a.policy().ResetGrants()
	a.sessionUsage = Usage{}
}

type Restored struct {
	Messages          []message.Message
	LastUsage         Usage
	LastUsageMessages int
	SessionUsage      Usage
}

func (a *Agent) Restore(r Restored) int {
	a.policy().ResetGrants()
	a.History = slices.Clone(r.Messages)
	a.lastUsage = r.LastUsage
	a.lastUsageCover = r.LastUsageMessages
	a.sessionUsage = r.SessionUsage
	a.recordErr = nil
	return a.closeOpenToolCalls()
}

func (a *Agent) closeOpenToolCalls() int {
	if len(a.History) == 0 {
		return 0
	}
	last := a.History[len(a.History)-1]
	if last.Role != message.RoleAssistant {
		return 0
	}
	var results []message.ContentBlock
	for _, block := range last.Content {
		if call, ok := block.(message.ToolCallBlock); ok {
			results = append(results, message.ToolResultBlock{ToolCallID: call.ID, Name: call.Name, Content: InterruptedResult, IsError: true})
		}
	}
	if len(results) > 0 {
		a.appendHistory(message.Message{Role: message.RoleUser, Content: results}, nil)
	}
	return len(results)
}

func (a *Agent) appendHistory(m message.Message, usage *Usage) {
	a.History = append(a.History, m)
	if a.Recorder == nil || a.recordErr != nil {
		return
	}
	if err := a.Recorder.Record(m, usage); err != nil {
		a.recordErr = err
	}
}

func (a *Agent) system() string {
	var sb strings.Builder
	sb.WriteString(systemPrompt)
	if len(a.Instructions) > 0 {
		sb.WriteString("\n\n" + instructionsPrompt)
		for _, f := range a.Instructions {
			fmt.Fprintf(&sb, "\n\n<instructions path=\"%s\">\n%s\n</instructions>", f.Path, f.Content)
		}
	}
	if len(a.Skills) > 0 {
		sb.WriteString("\n\n" + skillsPrompt + "\n")
		for _, s := range a.Skills {
			fmt.Fprintf(&sb, "\n- %s: %s", s.Name, s.Description)
		}
	}
	return sb.String()
}

func (a *Agent) request() provider.CompleteRequest {
	return provider.CompleteRequest{
		System:   a.system(),
		Messages: a.History,
		Tools:    a.Tools.Definitions(),
	}
}

func (a *Agent) recordUsage(u Usage) {
	a.lastUsage = u
	a.lastUsageCover = len(a.History)
	a.sessionUsage = a.sessionUsage.Add(u)
	if a.OnUsage != nil {
		a.OnUsage(a.sessionUsage)
	}
}

func (a *Agent) maxIterations() int {
	if a.MaxIterations > 0 {
		return a.MaxIterations
	}
	return defaultMaxIterations
}

func (a *Agent) RunTurn(ctx context.Context, userInput string, ask PermissionAsker) error {
	a.appendHistory(message.Message{
		Role:    message.RoleUser,
		Content: []message.ContentBlock{message.TextBlock{Text: userInput}},
	}, nil)

	max := a.maxIterations()
	for i := 0; i < max; i++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("agent: turn cancelled: %w", err)
		}

		resp, err := a.Provider.Complete(ctx, a.request())
		if err != nil {
			return fmt.Errorf("agent: provider complete: %w", err)
		}

		a.appendHistory(resp.Message, &resp.Usage)
		a.recordUsage(resp.Usage)
		if text := resp.Message.Text(); text != "" && a.OnAssistantText != nil {
			a.OnAssistantText(text)
		}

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
			return nil
		}

		a.appendHistory(message.Message{
			Role:    message.RoleUser,
			Content: results,
		}, nil)
	}

	return fmt.Errorf("agent: hit the %d-iteration limit without finishing the turn", max)
}

func (a *Agent) executeToolCall(ctx context.Context, call message.ToolCallBlock, ask PermissionAsker) message.ContentBlock {
	finish := func(result tool.Result) message.ContentBlock {
		if a.OnToolResult != nil {
			a.OnToolResult(call.Name, result)
		}
		return message.ToolResultBlock{ToolCallID: call.ID, Name: call.Name, Content: result.Content, IsError: result.IsError}
	}

	t, ok := a.Tools.Get(call.Name)
	if !ok {
		return finish(tool.ErrorResultf("unknown tool %q", call.Name))
	}

	if a.OnToolCall != nil {
		a.OnToolCall(call.Name, call.Input)
	}

	policy := a.policy()
	if needAsk, canRemember := policy.check(t, call.Input); needAsk {
		decision := ask(PermissionRequest{Tool: call.Name, Input: call.Input, CanRemember: canRemember})
		if decision == Deny {
			return finish(tool.ErrorResultf(DeniedResult))
		}
		if decision == AllowSession && canRemember {
			policy.Grant(call.Name)
		}
	}

	result, err := t.Execute(ctx, call.Input)
	if err != nil {
		return finish(tool.ErrorResultf("tool execution error: %v", err))
	}
	return finish(result)
}
