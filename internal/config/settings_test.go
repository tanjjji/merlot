package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func loadSettingsFrom(t *testing.T, content string) (Settings, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	writeFile(t, path, content)
	s, found, err := LoadSettings(path)
	if err == nil && !found {
		t.Fatal("expected an existing file to be reported as found")
	}
	return s, err
}

func TestLoadSettings_MissingUsesDefaults(t *testing.T) {
	s, found, err := LoadSettings(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Error("expected a missing file to be reported as not found")
	}
	if !reflect.DeepEqual(s, DefaultSettings()) {
		t.Errorf("settings = %+v, want the defaults", s)
	}
	if !s.Instructions.Enabled || len(s.Instructions.Files) == 0 || s.Instructions.Files[0] != "AGENTS.md" {
		t.Errorf("unexpected defaults %+v", s.Instructions)
	}
}

func TestLoadSettings_OmittedKeysKeepTheirDefaults(t *testing.T) {
	defaults := DefaultSettings().Instructions
	cases := []struct {
		name    string
		content string
		want    InstructionSettings
	}{
		{"empty object", `{}`, defaults},
		{"only the switch", `{"instructions":{"enabled":false}}`, InstructionSettings{Enabled: false, Files: defaults.Files}},
		{"only the files", `{"instructions":{"files":["AGENTS.md"]}}`, InstructionSettings{Enabled: true, Files: []string{"AGENTS.md"}}},
		{"empty file list", `{"instructions":{"files":[]}}`, InstructionSettings{Enabled: true, Files: []string{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := loadSettingsFrom(t, tc.content)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(s.Instructions, tc.want) {
				t.Errorf("instructions = %+v, want %+v", s.Instructions, tc.want)
			}
		})
	}
}

func TestLoadSettings_Invalid(t *testing.T) {
	cases := map[string]string{
		"malformed json":       `{"instructions":`,
		"unknown section":      `{"instruction":{"enabled":false}}`,
		"unknown field":        `{"instructions":{"enable":false}}`,
		"wrong type":           `{"instructions":{"enabled":"no"}}`,
		"empty file name":      `{"instructions":{"files":[""]}}`,
		"absolute path":        `{"instructions":{"files":["/etc/AGENTS.md"]}}`,
		"outside the root":     `{"instructions":{"files":["../AGENTS.md"]}}`,
		"duplicate file":       `{"instructions":{"files":["AGENTS.md","AGENTS.md"]}}`,
		"duplicate once clean": `{"instructions":{"files":["AGENTS.md","./AGENTS.md"]}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := loadSettingsFrom(t, content); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestSaveSettings_WritesTheDefaultsAsEditableJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	if err := SaveSettings(path, DefaultSettings()); err != nil {
		t.Fatal(err)
	}

	s, found, err := LoadSettings(path)
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if !reflect.DeepEqual(s, DefaultSettings()) {
		t.Errorf("settings = %+v, want the defaults", s)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"{\n  \"instructions\": {\n    \"enabled\": true,", "\"AGENTS.md\"", "\n}\n"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("expected %q in the saved file:\n%s", want, raw)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %o, want 600", perm)
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("expected only settings.json in the dir, got %d files", len(files))
	}
}
