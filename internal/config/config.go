package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	APIAnthropic = "anthropic"
	APIOpenAI    = "openai"
	APIGoogle    = "google"
)

const ReservedProvider = "env"

type Model struct {
	ID string `json:"id"`
}

type Provider struct {
	API     string  `json:"api"`
	BaseURL string  `json:"baseUrl"`
	APIKey  string  `json:"apiKey,omitempty"`
	Models  []Model `json:"models"`
}

type Catalog struct {
	Providers map[string]Provider `json:"providers"`
}

type State struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type Entry struct {
	Provider  string
	Model     string
	API       string
	BaseURL   string
	APIKeyEnv string
}

func (e Entry) Key() string {
	if e.APIKeyEnv == "" {
		return ""
	}
	return os.Getenv(e.APIKeyEnv)
}

func (e Entry) MissingKey() bool {
	return e.APIKeyEnv != "" && e.Key() == ""
}

func ValidAPI(api string) bool {
	switch api {
	case APIAnthropic, APIOpenAI, APIGoogle:
		return true
	}
	return false
}

func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: locating user config dir: %w", err)
	}
	return filepath.Join(base, "merlot"), nil
}

func CatalogPath(dir string) string { return filepath.Join(dir, "models.json") }

func StatePath(dir string) string { return filepath.Join(dir, "state.json") }

func LoadCatalog(path string) (Catalog, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Catalog{}, nil
	}
	if err != nil {
		return Catalog{}, fmt.Errorf("config: reading %s: %w", path, err)
	}

	var c Catalog
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Catalog{}, fmt.Errorf("config: parsing %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return Catalog{}, fmt.Errorf("config: %s: %w", path, err)
	}
	return c, nil
}

func (c Catalog) Validate() error {
	for _, name := range c.providerNames() {
		p := c.Providers[name]
		switch {
		case name == "":
			return fmt.Errorf("provider name must not be empty")
		case name == ReservedProvider:
			return fmt.Errorf("provider name %q is reserved", ReservedProvider)
		case strings.ContainsAny(name, "/ \t"):
			return fmt.Errorf("provider %q: name must not contain '/' or spaces", name)
		case !ValidAPI(p.API):
			return fmt.Errorf("provider %q: api must be %q, %q or %q, got %q", name, APIAnthropic, APIOpenAI, APIGoogle, p.API)
		case p.BaseURL == "":
			return fmt.Errorf("provider %q: baseUrl is not set", name)
		case len(p.Models) == 0:
			return fmt.Errorf("provider %q: models is empty", name)
		}
		seen := make(map[string]bool, len(p.Models))
		for i, m := range p.Models {
			if m.ID == "" {
				return fmt.Errorf("provider %q: models[%d] has no id", name, i)
			}
			if seen[m.ID] {
				return fmt.Errorf("provider %q: model %q is listed twice", name, m.ID)
			}
			seen[m.ID] = true
		}
	}
	return nil
}

func (c Catalog) providerNames() []string {
	names := make([]string, 0, len(c.Providers))
	for name := range c.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (c Catalog) Entries() []Entry {
	var entries []Entry
	for _, name := range c.providerNames() {
		p := c.Providers[name]
		for _, m := range p.Models {
			entries = append(entries, Entry{
				Provider:  name,
				Model:     m.ID,
				API:       p.API,
				BaseURL:   p.BaseURL,
				APIKeyEnv: p.APIKey,
			})
		}
	}
	return entries
}

func (c Catalog) Find(provider, model string) (Entry, bool) {
	p, ok := c.Providers[provider]
	if !ok {
		return Entry{}, false
	}
	for _, m := range p.Models {
		if m.ID == model {
			return Entry{Provider: provider, Model: m.ID, API: p.API, BaseURL: p.BaseURL, APIKeyEnv: p.APIKey}, true
		}
	}
	return Entry{}, false
}

func LoadState(path string) (State, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, fmt.Errorf("config: reading %s: %w", path, err)
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		return State{}, false, fmt.Errorf("config: parsing %s: %w", path, err)
	}
	return s, true, nil
}

func SaveState(path string, s State) error {
	return writeJSON(path, "state", s)
}

func writeJSON(path, what string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("config: encoding %s: %w", what, err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: creating %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, "."+what+"-*.json")
	if err != nil {
		return fmt.Errorf("config: saving %s: %w", what, err)
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("config: saving %s: %w", what, err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("config: saving %s: %w", what, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: saving %s: %w", what, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("config: saving %s: %w", what, err)
	}
	return nil
}
