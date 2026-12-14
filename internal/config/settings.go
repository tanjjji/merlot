package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type InstructionSettings struct {
	Enabled bool     `json:"enabled"`
	Files   []string `json:"files"`
}

type Settings struct {
	Instructions InstructionSettings `json:"instructions"`
}

func DefaultSettings() Settings {
	return Settings{
		Instructions: InstructionSettings{
			Enabled: true,
			Files:   []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md", "GEMINI.md"},
		},
	}
}

func SettingsPath(dir string) string { return filepath.Join(dir, "settings.json") }

func LoadSettings(path string) (Settings, bool, error) {
	s := DefaultSettings()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	}
	if err != nil {
		return Settings{}, false, fmt.Errorf("config: reading %s: %w", path, err)
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, false, fmt.Errorf("config: parsing %s: %w", path, err)
	}
	if err := s.Validate(); err != nil {
		return Settings{}, false, fmt.Errorf("config: %s: %w", path, err)
	}
	return s, true, nil
}

func SaveSettings(path string, s Settings) error {
	return writeJSON(path, "settings", s)
}

func (s Settings) Validate() error {
	seen := make(map[string]bool, len(s.Instructions.Files))
	for i, name := range s.Instructions.Files {
		clean := filepath.Clean(name)
		switch {
		case name == "":
			return fmt.Errorf("instructions.files[%d] is empty", i)
		case !filepath.IsLocal(name):
			return fmt.Errorf("instructions.files[%d]: %q must be a relative path inside the project root", i, name)
		case seen[clean]:
			return fmt.Errorf("instructions.files: %q is listed twice", name)
		}
		seen[clean] = true
	}
	return nil
}
