package permission

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Rule matches calls to a specific tool, optionally narrowed by Pattern:
// a path glob for path-taking tools (Read, Write, Edit, Grep, Glob), or a
// command-prefix pattern for Bash. An empty Pattern matches every call to
// ToolName.
type Rule struct {
	ToolName string
	Pattern  string
	Decision Decision
}

// DefaultRules is the MVP's hardcoded policy: read-only tools are always
// allowed, mutating tools always ask. No Deny rules ship by default, but
// the evaluator supports them so config-driven deny-listing is a pure
// addition later, not a rework.
var DefaultRules = []Rule{
	{ToolName: "Read", Decision: Allow},
	{ToolName: "Grep", Decision: Allow},
	{ToolName: "Glob", Decision: Allow},
	{ToolName: "Write", Decision: Ask},
	{ToolName: "Edit", Decision: Ask},
	{ToolName: "Bash", Decision: Ask},
}

// RuleGate implements Gate over an ordered list of Rules.
type RuleGate struct {
	Rules []Rule
}

func NewRuleGate(rules []Rule) *RuleGate {
	return &RuleGate{Rules: rules}
}

func (g *RuleGate) Check(toolName string, input json.RawMessage) (Decision, string, error) {
	best := Ask // safe default when nothing matches
	matched := false

	for _, r := range g.Rules {
		if r.ToolName != toolName {
			continue
		}
		ok, err := matchesPattern(toolName, r.Pattern, input)
		if err != nil {
			return Ask, "", fmt.Errorf("permission: evaluating rule for %s: %w", toolName, err)
		}
		if !ok {
			continue
		}
		matched = true
		// Deny always wins outright, regardless of rule order.
		if r.Decision == Deny {
			return Deny, describe(toolName, input), nil
		}
		if r.Decision == Allow && best != Deny {
			best = Allow
		}
	}

	if !matched {
		return Ask, describe(toolName, input), nil
	}
	if best == Allow {
		return Allow, "", nil
	}
	return Ask, describe(toolName, input), nil
}

func matchesPattern(toolName, pattern string, input json.RawMessage) (bool, error) {
	if pattern == "" {
		return true, nil
	}

	switch toolName {
	case "Bash":
		var in struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return false, err
		}
		return strings.HasPrefix(in.Command, pattern), nil
	default:
		var in struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return false, err
		}
		if in.Path == "" {
			return false, nil
		}
		return doublestar.Match(pattern, in.Path)
	}
}

func describe(toolName string, input json.RawMessage) string {
	switch toolName {
	case "Bash":
		var in struct {
			Command string `json:"command"`
		}
		json.Unmarshal(input, &in)
		return fmt.Sprintf("run: %s", in.Command)
	case "Write":
		var in struct {
			Path string `json:"path"`
		}
		json.Unmarshal(input, &in)
		return fmt.Sprintf("write to %s", in.Path)
	case "Edit":
		var in struct {
			Path string `json:"path"`
		}
		json.Unmarshal(input, &in)
		return fmt.Sprintf("edit %s", in.Path)
	default:
		return fmt.Sprintf("%s(%s)", toolName, string(input))
	}
}

var _ Gate = (*RuleGate)(nil)
