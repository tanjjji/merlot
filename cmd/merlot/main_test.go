package main

import (
	"strings"
	"testing"
)

func TestPromptProviderChoice(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"blank line defaults to anthropic", "\n", "anthropic"},
		{"explicit 1 is anthropic", "1\n", "anthropic"},
		{"garbage input defaults to anthropic", "nonsense\n", "anthropic"},
		{"2 selects ollama", "2\n", "ollama"},
		{"the word ollama selects ollama", "ollama\n", "ollama"},
		{"openai-compat selects ollama", "openai-compat\n", "ollama"},
		{"surrounding whitespace is trimmed", "  2  \n", "ollama"},
		{"no trailing newline (EOF) still parses", "2", "ollama"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := promptProviderChoice(strings.NewReader(tc.input))
			if err != nil {
				t.Fatalf("promptProviderChoice: %v", err)
			}
			if got != tc.want {
				t.Errorf("promptProviderChoice(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}
