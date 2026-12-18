package agent

import (
	"context"
	"testing"

	"github.com/tanjjji/merlot/internal/provider"
)

type askLog struct {
	requests []PermissionRequest
	answer   Decision
}

func (l *askLog) ask(req PermissionRequest) Decision {
	l.requests = append(l.requests, req)
	return l.answer
}

func runCommands(t *testing.T, a *Agent, ask PermissionAsker, commands ...string) {
	t.Helper()
	var responses []provider.CompleteResponse
	for i, c := range commands {
		responses = append(responses, toolCallResponse("c"+string(rune('a'+i)), "Bash", `{"command":"`+c+`"}`))
	}
	responses = append(responses, textResponse("done"))
	a.Provider = &fakeProvider{responses: responses}
	if err := a.RunTurn(context.Background(), "go", ask); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
}

func TestPolicy_GrantedToolIsNotAskedAgain(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	l := &askLog{answer: AllowSession}

	runCommands(t, a, l.ask, "true", "true", "true")

	if len(l.requests) != 1 {
		t.Fatalf("asked %d times, want 1", len(l.requests))
	}
	if !l.requests[0].CanRemember {
		t.Error("the first request should offer to remember")
	}
}

func TestPolicy_AllowOnceAsksAgain(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	l := &askLog{answer: AllowOnce}

	runCommands(t, a, l.ask, "true", "true")

	if len(l.requests) != 2 {
		t.Fatalf("asked %d times, want 2", len(l.requests))
	}
}

func TestPolicy_DenyDoesNotGrant(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	l := &askLog{answer: Deny}

	runCommands(t, a, l.ask, "true", "true")

	if len(l.requests) != 2 {
		t.Fatalf("asked %d times, want 2", len(l.requests))
	}
}

func TestPolicy_AlwaysAskBeatsSessionGrant(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	a.Policy = NewPolicy([]Rule{{Tool: "bash", Commands: []string{"git"}}})
	l := &askLog{answer: AllowSession}

	runCommands(t, a, l.ask, "true", "true", "git --version", "git --version", "true && git --version")

	var remember []bool
	for _, r := range l.requests {
		remember = append(remember, r.CanRemember)
	}
	want := []bool{true, false, false, false}
	if len(remember) != len(want) {
		t.Fatalf("asked %d times (%v), want %d", len(remember), remember, len(want))
	}
	for i := range want {
		if remember[i] != want[i] {
			t.Errorf("request %d: CanRemember = %v, want %v", i, remember[i], want[i])
		}
	}
}

func TestPolicy_RuleWithoutCommandsCoversTheWholeTool(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	a.Policy = NewPolicy([]Rule{{Tool: "Bash"}})
	l := &askLog{answer: AllowSession}

	runCommands(t, a, l.ask, "true", "true")

	if len(l.requests) != 2 || l.requests[0].CanRemember {
		t.Fatalf("every call should ask without remembering, got %+v", l.requests)
	}
}

func TestPolicy_NewSessionAndRestoreDropGrants(t *testing.T) {
	a := newTestAgent(t.TempDir(), nil)
	a.Policy = NewPolicy(nil)
	a.Policy.Grant("Bash")

	a.NewSession()
	l := &askLog{answer: AllowOnce}
	runCommands(t, a, l.ask, "true")
	if len(l.requests) != 1 {
		t.Fatalf("NewSession should drop grants, asked %d times", len(l.requests))
	}

	a.Policy.Grant("Bash")
	a.Restore(Restored{})
	l = &askLog{answer: AllowOnce}
	runCommands(t, a, l.ask, "true")
	if len(l.requests) != 1 {
		t.Fatalf("Restore should drop grants, asked %d times", len(l.requests))
	}
}
