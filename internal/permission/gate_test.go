package permission

import (
	"encoding/json"
	"testing"
)

func TestRuleGate_DefaultRules(t *testing.T) {
	gate := NewRuleGate(DefaultRules)

	tests := []struct {
		tool  string
		input string
		want  Decision
	}{
		{"Read", `{"path":"a.go"}`, Allow},
		{"Grep", `{"pattern":"foo"}`, Allow},
		{"Glob", `{"pattern":"**/*.go"}`, Allow},
		{"Write", `{"path":"a.go","content":"x"}`, Ask},
		{"Edit", `{"path":"a.go","old_string":"x","new_string":"y"}`, Ask},
		{"Bash", `{"command":"ls"}`, Ask},
	}

	for _, tc := range tests {
		t.Run(tc.tool, func(t *testing.T) {
			got, _, err := gate.Check(tc.tool, json.RawMessage(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Check(%s) = %v, want %v", tc.tool, got, tc.want)
			}
		})
	}
}

func TestRuleGate_UnknownToolDefaultsToAsk(t *testing.T) {
	gate := NewRuleGate(DefaultRules)
	got, desc, err := gate.Check("SomeFutureTool", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if got != Ask {
		t.Errorf("Check(unknown tool) = %v, want Ask", got)
	}
	if desc == "" {
		t.Error("expected a non-empty description for Ask")
	}
}

func TestRuleGate_DenyWinsOverGenericAllow(t *testing.T) {
	rules := []Rule{
		{ToolName: "Edit", Decision: Allow}, // generic allow-everything
		{ToolName: "Edit", Pattern: "**/secrets.env", Decision: Deny},
	}
	gate := NewRuleGate(rules)

	t.Run("denied path", func(t *testing.T) {
		got, desc, err := gate.Check("Edit", json.RawMessage(`{"path":"config/secrets.env","old_string":"a","new_string":"b"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got != Deny {
			t.Errorf("Check = %v, want Deny", got)
		}
		if desc == "" {
			t.Error("expected a description explaining the denial")
		}
	})

	t.Run("other paths still allowed", func(t *testing.T) {
		got, _, err := gate.Check("Edit", json.RawMessage(`{"path":"main.go","old_string":"a","new_string":"b"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got != Allow {
			t.Errorf("Check = %v, want Allow", got)
		}
	})
}

func TestRuleGate_PatternScopedAsk(t *testing.T) {
	rules := []Rule{
		{ToolName: "Bash", Pattern: "git ", Decision: Allow},
	}
	gate := NewRuleGate(rules)

	t.Run("matching prefix allowed", func(t *testing.T) {
		got, _, err := gate.Check("Bash", json.RawMessage(`{"command":"git status"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got != Allow {
			t.Errorf("Check = %v, want Allow", got)
		}
	})

	t.Run("non-matching command falls back to ask", func(t *testing.T) {
		got, _, err := gate.Check("Bash", json.RawMessage(`{"command":"rm -rf /"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got != Ask {
			t.Errorf("Check = %v, want Ask", got)
		}
	})
}
