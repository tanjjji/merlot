package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const sampleCatalog = `{
  "providers": {
    "ollama": {
      "api": "openai",
      "baseUrl": "http://localhost:11434/v1",
      "models": [{ "id": "qwen3-coder" }, { "id": "llama3" }]
    },
    "anthropic": {
      "api": "anthropic",
      "baseUrl": "https://api.anthropic.com",
      "apiKey": "TEST_ANTHROPIC_KEY",
      "models": [{ "id": "claude-opus-5-5" }]
    }
  }
}`

func TestLoadCatalog_Missing(t *testing.T) {
	c, err := LoadCatalog(filepath.Join(t.TempDir(), "models.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Entries()) != 0 {
		t.Errorf("expected no entries, got %v", c.Entries())
	}
}

func TestLoadCatalog_EntriesAndFind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	writeFile(t, path, sampleCatalog)

	c, err := LoadCatalog(path)
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, e := range c.Entries() {
		got = append(got, e.Provider+"/"+e.Model)
	}
	want := "anthropic/claude-opus-5-5,ollama/qwen3-coder,ollama/llama3"
	if strings.Join(got, ",") != want {
		t.Errorf("entries = %v, want %s", got, want)
	}

	e, ok := c.Find("anthropic", "claude-opus-5-5")
	if !ok {
		t.Fatal("expected to find anthropic/claude-opus-5-5")
	}
	if e.API != APIAnthropic || e.BaseURL != "https://api.anthropic.com" || e.APIKeyEnv != "TEST_ANTHROPIC_KEY" {
		t.Errorf("unexpected entry %+v", e)
	}
	if _, ok := c.Find("ollama", "claude-opus-5-5"); ok {
		t.Error("expected no match for a model under another provider")
	}
}

func TestEntry_Key(t *testing.T) {
	e := Entry{APIKeyEnv: "TEST_MERLOT_KEY"}
	t.Setenv("TEST_MERLOT_KEY", "")
	if !e.MissingKey() {
		t.Error("expected key to be missing")
	}
	t.Setenv("TEST_MERLOT_KEY", "secret")
	if e.MissingKey() || e.Key() != "secret" {
		t.Errorf("expected key from env, got %q", e.Key())
	}
	if (Entry{}).MissingKey() {
		t.Error("an entry without apiKey never misses its key")
	}
}

func TestLoadCatalog_Invalid(t *testing.T) {
	cases := map[string]string{
		"bad api":        `{"providers":{"x":{"api":"other","baseUrl":"http://a","models":[{"id":"m"}]}}}`,
		"no base url":    `{"providers":{"x":{"api":"openai","models":[{"id":"m"}]}}}`,
		"no models":      `{"providers":{"x":{"api":"openai","baseUrl":"http://a","models":[]}}}`,
		"empty id":       `{"providers":{"x":{"api":"openai","baseUrl":"http://a","models":[{"id":""}]}}}`,
		"duplicate id":   `{"providers":{"x":{"api":"openai","baseUrl":"http://a","models":[{"id":"m"},{"id":"m"}]}}}`,
		"reserved name":  `{"providers":{"env":{"api":"openai","baseUrl":"http://a","models":[{"id":"m"}]}}}`,
		"slash in name":  `{"providers":{"a/b":{"api":"openai","baseUrl":"http://a","models":[{"id":"m"}]}}}`,
		"unknown field":  `{"providers":{"x":{"api":"openai","base_url":"http://a","models":[{"id":"m"}]}}}`,
		"malformed json": `{"providers":`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "models.json")
			writeFile(t, path, content)
			if _, err := LoadCatalog(path); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestState_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")

	if _, ok, err := LoadState(path); err != nil || ok {
		t.Fatalf("missing state: ok=%v err=%v", ok, err)
	}

	want := State{Provider: "ollama", Model: "qwen3-coder"}
	if err := SaveState(path, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := LoadState(path)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %o, want 600", perm)
	}

	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("expected only state.json in the dir, got %d files", len(files))
	}
}

func TestDir_UsesXDGConfigHome(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(base, "merlot") {
		t.Errorf("dir = %s", dir)
	}
}
