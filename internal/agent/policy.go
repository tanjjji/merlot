package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/tanjjji/merlot/internal/tool"
)

type Decision int

const (
	Deny Decision = iota
	AllowOnce
	AllowSession
)

type PermissionRequest struct {
	Tool        string
	Input       json.RawMessage
	CanRemember bool
}

type PermissionAsker func(PermissionRequest) Decision

type Rule struct {
	Tool     string
	Commands []string
}

type Policy struct {
	mu      sync.Mutex
	rules   []Rule
	granted map[string]bool
}

func NewPolicy(rules []Rule) *Policy {
	return &Policy{rules: slices.Clone(rules), granted: make(map[string]bool)}
}

func (p *Policy) Rules() []Rule {
	return slices.Clone(p.rules)
}

func (p *Policy) ResetGrants() {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.granted)
}

func (p *Policy) Grant(toolName string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.granted[toolName] = true
}

func (p *Policy) check(t tool.Tool, input json.RawMessage) (ask, canRemember bool) {
	for _, r := range p.rules {
		if r.matches(t, input) {
			return true, false
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.granted[t.Name()] {
		return false, false
	}
	return true, true
}

func (r Rule) matches(t tool.Tool, input json.RawMessage) bool {
	if !strings.EqualFold(r.Tool, t.Name()) {
		return false
	}
	if len(r.Commands) == 0 {
		return true
	}
	s, ok := t.(tool.Subjecter)
	if !ok {
		return true
	}
	for _, subject := range s.Subjects(input) {
		if slices.Contains(r.Commands, subject) {
			return true
		}
	}
	return false
}
