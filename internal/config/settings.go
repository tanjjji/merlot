package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type InstructionSettings struct {
	Enabled bool     `json:"enabled"`
	Files   []string `json:"files"`
}

type SkillScope struct {
	Enabled bool     `json:"enabled"`
	Dirs    []string `json:"dirs"`
}

type SkillSettings struct {
	Enabled bool       `json:"enabled"`
	Project SkillScope `json:"project"`
	Global  SkillScope `json:"global"`
}

type SessionSettings struct {
	Enabled bool `json:"enabled"`
}

type PermissionRule struct {
	Tool     string   `json:"tool"`
	Commands []string `json:"commands,omitempty"`
}

type PermissionSettings struct {
	AlwaysAsk []PermissionRule `json:"always_ask"`
}

type Settings struct {
	Instructions InstructionSettings `json:"instructions"`
	Skills       SkillSettings       `json:"skills"`
	Sessions     SessionSettings     `json:"sessions"`
	Permissions  PermissionSettings  `json:"permissions"`
}

func DefaultSettings() Settings {
	return Settings{
		Instructions: InstructionSettings{
			Enabled: true,
			Files:   []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md", "GEMINI.md"},
		},
		Skills: SkillSettings{
			Enabled: true,
			Project: SkillScope{Enabled: true, Dirs: []string{".claude/skills", ".agents/skills"}},
			Global:  SkillScope{Enabled: true, Dirs: []string{"~/.claude/skills", "~/.agents/skills"}},
		},
		Sessions:    SessionSettings{Enabled: true},
		Permissions: PermissionSettings{AlwaysAsk: []PermissionRule{}},
	}
}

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
	if err := s.Permissions.validate(); err != nil {
		return err
	}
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

	if err := validateDirs("skills.project.dirs", s.Skills.Project.Dirs, func(dir string) error {
		if strings.HasPrefix(dir, "~") {
			return errors.New("points at the home directory: list it in skills.global.dirs")
		}
		if !filepath.IsLocal(dir) {
			return errors.New("must be a relative path inside the project root")
		}
		return nil
	}); err != nil {
		return err
	}
	return validateDirs("skills.global.dirs", s.Skills.Global.Dirs, func(dir string) error {
		if dir == "~" || strings.HasPrefix(dir, "~/") || filepath.IsAbs(dir) {
			return nil
		}
		if strings.HasPrefix(dir, "~") {
			return errors.New("only ~/ is supported for the home directory")
		}
		return errors.New("must be an absolute path or start with ~/")
	})
}

func validateDirs(field string, dirs []string, check func(string) error) error {
	seen := make(map[string]bool, len(dirs))
	for i, dir := range dirs {
		if dir == "" {
			return fmt.Errorf("%s[%d] is empty", field, i)
		}
		if err := check(dir); err != nil {
			return fmt.Errorf("%s[%d]: %q %w", field, i, dir, err)
		}
		clean := filepath.Clean(dir)
		if seen[clean] {
			return fmt.Errorf("%s: %q is listed twice", field, dir)
		}
		seen[clean] = true
	}
	return nil
}

func (p PermissionSettings) validate() error {
	for i, rule := range p.AlwaysAsk {
		field := fmt.Sprintf("permissions.always_ask[%d]", i)
		if strings.TrimSpace(rule.Tool) == "" {
			return fmt.Errorf("%s.tool is empty", field)
		}
		seen := make(map[string]bool, len(rule.Commands))
		for j, cmd := range rule.Commands {
			switch {
			case cmd == "":
				return fmt.Errorf("%s.commands[%d] is empty", field, j)
			case strings.ContainsAny(cmd, " \t\n"):
				return fmt.Errorf("%s.commands[%d]: %q must be a single command name", field, j, cmd)
			case seen[cmd]:
				return fmt.Errorf("%s.commands: %q is listed twice", field, cmd)
			}
			seen[cmd] = true
		}
	}
	return nil
}
