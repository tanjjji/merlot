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

func TestLoadSettings_SkillScopesKeepTheirDefaults(t *testing.T) {
	defaults := DefaultSettings()
	cases := []struct {
		name    string
		content string
		want    SkillSettings
	}{
		{"master switch only", `{"skills":{"enabled":false}}`,
			SkillSettings{Enabled: false, Project: defaults.Skills.Project, Global: defaults.Skills.Global}},
		{"global off", `{"skills":{"global":{"enabled":false}}}`,
			SkillSettings{Enabled: true, Project: defaults.Skills.Project, Global: SkillScope{Enabled: false, Dirs: defaults.Skills.Global.Dirs}}},
		{"project off", `{"skills":{"project":{"enabled":false}}}`,
			SkillSettings{Enabled: true, Project: SkillScope{Enabled: false, Dirs: defaults.Skills.Project.Dirs}, Global: defaults.Skills.Global}},
		{"custom dirs", `{"skills":{"project":{"dirs":["team/skills"]},"global":{"dirs":["/opt/skills","~/skills","~"]}}}`,
			SkillSettings{Enabled: true, Project: SkillScope{Enabled: true, Dirs: []string{"team/skills"}}, Global: SkillScope{Enabled: true, Dirs: []string{"/opt/skills", "~/skills", "~"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := loadSettingsFrom(t, tc.content)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(s.Skills, tc.want) {
				t.Errorf("skills = %+v, want %+v", s.Skills, tc.want)
			}
			if !reflect.DeepEqual(s.Instructions, defaults.Instructions) {
				t.Errorf("instructions = %+v, want the defaults", s.Instructions)
			}
		})
	}
}

func TestLoadSettings_Invalid(t *testing.T) {
	cases := map[string]string{
		"malformed json":        `{"instructions":`,
		"unknown section":       `{"instruction":{"enabled":false}}`,
		"unknown field":         `{"instructions":{"enable":false}}`,
		"wrong type":            `{"instructions":{"enabled":"no"}}`,
		"empty file name":       `{"instructions":{"files":[""]}}`,
		"absolute path":         `{"instructions":{"files":["/etc/AGENTS.md"]}}`,
		"outside the root":      `{"instructions":{"files":["../AGENTS.md"]}}`,
		"duplicate file":        `{"instructions":{"files":["AGENTS.md","AGENTS.md"]}}`,
		"duplicate once clean":  `{"instructions":{"files":["AGENTS.md","./AGENTS.md"]}}`,
		"old flat skills dirs":  `{"skills":{"dirs":[".claude/skills"]}}`,
		"unknown scope":         `{"skills":{"user":{"enabled":false}}}`,
		"empty project dir":     `{"skills":{"project":{"dirs":[""]}}}`,
		"absolute project dir":  `{"skills":{"project":{"dirs":["/opt/skills"]}}}`,
		"home project dir":      `{"skills":{"project":{"dirs":["~/skills"]}}}`,
		"project dir outside":   `{"skills":{"project":{"dirs":["../skills"]}}}`,
		"duplicate project dir": `{"skills":{"project":{"dirs":["skills","./skills"]}}}`,
		"relative global dir":   `{"skills":{"global":{"dirs":["skills"]}}}`,
		"other user's home":     `{"skills":{"global":{"dirs":["~bob/skills"]}}}`,
		"duplicate global dir":  `{"skills":{"global":{"dirs":["~/skills","~/skills/"]}}}`,
		"empty global dir":      `{"skills":{"global":{"dirs":[""]}}}`,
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

func TestLoadSettings_SessionsDefaultToOn(t *testing.T) {
	cases := map[string]bool{
		`{}`:                                 true,
		`{"instructions":{"enabled":false}}`: true,
		`{"sessions":{}}`:                    true,
		`{"sessions":{"enabled":false}}`:     false,
		`{"sessions":{"enabled":true}}`:      true,
	}
	for content, want := range cases {
		s, err := loadSettingsFrom(t, content)
		if err != nil {
			t.Fatalf("%s: %v", content, err)
		}
		if s.Sessions.Enabled != want {
			t.Errorf("%s: sessions.enabled = %v, want %v", content, s.Sessions.Enabled, want)
		}
	}

	if _, err := loadSettingsFrom(t, `{"sessions":{"enable":false}}`); err == nil {
		t.Error("expected an unknown sessions key to be rejected")
	}
}

func TestLoadSettings_PermissionsDefaultToNoRules(t *testing.T) {
	s, err := loadSettingsFrom(t, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Permissions.AlwaysAsk) != 0 {
		t.Errorf("always_ask = %v, want empty", s.Permissions.AlwaysAsk)
	}
}

func TestLoadSettings_ReadsAlwaysAskRules(t *testing.T) {
	s, err := loadSettingsFrom(t, `{"permissions":{"always_ask":[{"tool":"Bash","commands":["git","rm"]},{"tool":"Write"}]}}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []PermissionRule{{Tool: "Bash", Commands: []string{"git", "rm"}}, {Tool: "Write"}}
	if !reflect.DeepEqual(s.Permissions.AlwaysAsk, want) {
		t.Errorf("always_ask = %+v, want %+v", s.Permissions.AlwaysAsk, want)
	}
}

func TestLoadSettings_RejectsInvalidPermissionRules(t *testing.T) {
	cases := map[string]string{
		`{"permissions":{"always_ask":[{"tool":""}]}}`:                              "tool is empty",
		`{"permissions":{"always_ask":[{"tool":"Bash","commands":[""]}]}}`:          "is empty",
		`{"permissions":{"always_ask":[{"tool":"Bash","commands":["git push"]}]}}`:  "single command",
		`{"permissions":{"always_ask":[{"tool":"Bash","commands":["git","git"]}]}}`: "listed twice",
		`{"permissions":{"always_ask":[{"tool":"Bash","command":["git"]}]}}`:        "unknown field",
	}
	for content, want := range cases {
		_, err := loadSettingsFrom(t, content)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error = %v, want it to mention %q", content, err, want)
		}
	}
}

func TestSettingsExample_LoadsCleanly(t *testing.T) {
	s, found, err := LoadSettings(filepath.Join("..", "..", "settings.json.example"))
	if err != nil || !found {
		t.Fatalf("settings.json.example: found=%v err=%v", found, err)
	}
	if len(s.Permissions.AlwaysAsk) == 0 {
		t.Error("the example should show an always_ask rule")
	}
}
