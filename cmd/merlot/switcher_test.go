package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
	"github.com/tanjjji/merlot/internal/session"
	"github.com/tanjjji/merlot/internal/tool"
)

func testCatalog() config.Catalog {
	return config.Catalog{Providers: map[string]config.Provider{
		"ollama": {
			API:     config.APIOpenAI,
			BaseURL: "http://localhost:11434/v1",
			Models:  []config.Model{{ID: "qwen3-coder"}},
		},
		"openrouter": {
			API:     config.APIOpenAI,
			BaseURL: "https://openrouter.ai/api/v1",
			APIKey:  "TEST_OPENROUTER_KEY",
			Models:  []config.Model{{ID: "qwen3-coder"}},
		},
		"anthropic": {
			API:     config.APIAnthropic,
			BaseURL: "https://api.anthropic.com",
			APIKey:  "TEST_ANTHROPIC_KEY",
			Models:  []config.Model{{ID: "claude-opus-5-5"}},
		},
	}}
}

func newTestSwitcher(t *testing.T) (*switcher, *agent.Agent) {
	t.Helper()
	t.Setenv("TEST_OPENROUTER_KEY", "or-key")
	t.Setenv("TEST_ANTHROPIC_KEY", "an-key")
	dir := t.TempDir()
	a := agent.New(nil, tool.NewRegistry())
	return &switcher{
		agent:       a,
		catalog:     testCatalog(),
		catalogPath: filepath.Join(dir, "models.json"),
		statePath:   filepath.Join(dir, "state.json"),
	}, a
}

func someHistory() []message.Message {
	return []message.Message{{Role: message.RoleUser, Content: []message.ContentBlock{message.TextBlock{Text: "hi"}}}}
}

func TestSwitcher_SameAPIKeepsHistory(t *testing.T) {
	s, a := newTestSwitcher(t)
	if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
		t.Fatal(err)
	}
	a.History = someHistory()

	reset, err := s.Use("openrouter", "qwen3-coder")
	if err != nil {
		t.Fatal(err)
	}
	if reset || len(a.History) != 1 {
		t.Errorf("reset=%v history=%d; want history kept", reset, len(a.History))
	}
	ad, ok := a.Provider.(*openaicompat.Adapter)
	if !ok || ad.BaseURL != "https://openrouter.ai/api/v1" || ad.APIKey != "or-key" {
		t.Errorf("unexpected provider %#v", a.Provider)
	}
}

func TestSwitcher_DifferentAPIResetsHistory(t *testing.T) {
	s, a := newTestSwitcher(t)
	if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
		t.Fatal(err)
	}
	a.History = someHistory()

	reset, err := s.Use("anthropic", "claude-opus-5-5")
	if err != nil {
		t.Fatal(err)
	}
	if !reset || len(a.History) != 0 {
		t.Errorf("reset=%v history=%d; want reset", reset, len(a.History))
	}
	if _, ok := a.Provider.(*anthropic.Adapter); !ok {
		t.Errorf("got %T, want *anthropic.Adapter", a.Provider)
	}
}

func TestSwitcher_UseSavesState(t *testing.T) {
	s, _ := newTestSwitcher(t)
	if _, err := s.start(config.State{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Use("openrouter", "qwen3-coder"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := config.LoadState(s.statePath)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if got != (config.State{Provider: "openrouter", Model: "qwen3-coder"}) {
		t.Errorf("saved %+v", got)
	}
}

func TestSwitcher_MissingKeyChangesNothing(t *testing.T) {
	s, a := newTestSwitcher(t)
	if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
		t.Fatal(err)
	}
	before := a.Provider
	t.Setenv("TEST_ANTHROPIC_KEY", "")

	_, err := s.Use("anthropic", "claude-opus-5-5")
	if err == nil || !strings.Contains(err.Error(), "TEST_ANTHROPIC_KEY") {
		t.Fatalf("expected an error naming the env var, got %v", err)
	}
	if a.Provider != before {
		t.Error("provider changed after a failed switch")
	}
	if _, ok, _ := config.LoadState(s.statePath); ok {
		t.Error("state saved after a failed switch")
	}

	for _, e := range s.Models() {
		if e.Provider == "anthropic" && !e.MissingKey {
			t.Error("expected anthropic entry to be marked as missing its key")
		}
	}
}

func TestSwitcher_UnknownModel(t *testing.T) {
	s, _ := newTestSwitcher(t)
	if _, err := s.start(config.State{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Use("ollama", "nope"); err == nil {
		t.Error("expected an error")
	}
	if _, err := s.Use("env", "anything"); err == nil {
		t.Error("expected an error without an env entry")
	}
}

func TestSwitcher_StartPrecedence(t *testing.T) {
	t.Run("env wins over state", func(t *testing.T) {
		s, _ := newTestSwitcher(t)
		s.env = &target{provider: "env", model: "m", api: config.APIGoogle, baseURL: "http://g"}
		if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
			t.Fatal(err)
		}
		if s.active.provider != "env" {
			t.Errorf("active = %+v", s.active)
		}
		models := s.Models()
		if len(models) != 4 || models[0].Provider != "env" || !models[0].Active {
			t.Errorf("models = %+v", models)
		}
	})

	t.Run("state", func(t *testing.T) {
		s, _ := newTestSwitcher(t)
		notice, err := s.start(config.State{Provider: "openrouter", Model: "qwen3-coder"}, true)
		if err != nil || notice != "" {
			t.Fatalf("notice=%q err=%v", notice, err)
		}
		if s.active.provider != "openrouter" {
			t.Errorf("active = %+v", s.active)
		}
	})

	t.Run("stale state falls back with a notice", func(t *testing.T) {
		s, _ := newTestSwitcher(t)
		notice, err := s.start(config.State{Provider: "gone", Model: "x"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if notice == "" || s.active.provider != "anthropic" {
			t.Errorf("notice=%q active=%+v", notice, s.active)
		}
	})

	t.Run("no state uses the first entry", func(t *testing.T) {
		s, _ := newTestSwitcher(t)
		if _, err := s.start(config.State{}, false); err != nil {
			t.Fatal(err)
		}
		if s.active.provider != "anthropic" {
			t.Errorf("active = %+v", s.active)
		}
	})

	t.Run("nothing configured", func(t *testing.T) {
		s, _ := newTestSwitcher(t)
		s.catalog = config.Catalog{}
		_, err := s.start(config.State{}, false)
		if err == nil || !strings.Contains(err.Error(), filepath.Base(s.catalogPath)) {
			t.Errorf("expected an error pointing at models.json, got %v", err)
		}
	})
}

func sessionLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []map[string]any
	for _, text := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var l map[string]any
		if err := json.Unmarshal([]byte(text), &l); err != nil {
			t.Fatalf("invalid line %s: %v", text, err)
		}
		lines = append(lines, l)
	}
	return lines
}

func TestSwitcher_RecordsModelChangesAndRotatesOnAPIChange(t *testing.T) {
	s, a := newTestSwitcher(t)
	root := t.TempDir()
	s.sessions = session.NewWriter(root, "/work")
	a.Recorder = s.sessions
	if _, err := s.start(config.State{Provider: "ollama", Model: "qwen3-coder"}, true); err != nil {
		t.Fatal(err)
	}
	hi := someHistory()[0]
	if err := s.sessions.Record(hi, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Use("openrouter", "qwen3-coder"); err != nil {
		t.Fatal(err)
	}
	if reset, err := s.Use("anthropic", "claude-opus-5-5"); err != nil || !reset {
		t.Fatalf("reset=%v err=%v", reset, err)
	}
	if err := s.sessions.Record(hi, nil); err != nil {
		t.Fatal(err)
	}
	s.sessions.Close()

	files, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	if len(files) != 2 {
		t.Fatalf("got %d session files, want one per api: %v", len(files), files)
	}
	var first, second []map[string]any
	for _, f := range files {
		lines := sessionLines(t, f)
		if lines[0]["api"] == "openai" {
			first = lines
		} else {
			second = lines
		}
	}

	if len(first) != 3 || first[0]["provider"] != "ollama" || first[2]["type"] != "model" || first[2]["provider"] != "openrouter" {
		t.Errorf("openai session = %v, want header (ollama), message, model change to openrouter", first)
	}
	if len(second) != 2 || second[0]["provider"] != "anthropic" || second[0]["model"] != "claude-opus-5-5" {
		t.Errorf("anthropic session = %v, want header (anthropic) and one message", second)
	}
}
