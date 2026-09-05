// Package permission implements the deny/allow/ask gate every mutating
// tool call passes through before execution.
package permission

import "encoding/json"

type Decision int

const (
	Allow Decision = iota
	Ask
	Deny
)

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case Ask:
		return "ask"
	case Deny:
		return "deny"
	default:
		return "unknown"
	}
}

// Gate decides whether a tool call may proceed. It never blocks on user
// input itself: when it returns Ask, the caller (the agent loop) is
// responsible for prompting and deciding how to proceed.
type Gate interface {
	// Check returns the decision for a call to toolName with the given
	// input, plus a human-readable description to show the user when the
	// decision is Ask.
	Check(toolName string, input json.RawMessage) (Decision, string, error)
}
