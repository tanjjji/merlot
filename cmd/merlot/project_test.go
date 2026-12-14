package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/instructions"
)

func writeProjectFile(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadSettings_CreatesTheBaseFileOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "merlot", "settings.json")

	s, notice, warnings, err := loadSettings(path)
	if err != nil || warnings != nil {
		t.Fatalf("err=%v warnings=%v", err, warnings)
	}
	if !reflect.DeepEqual(s, config.DefaultSettings()) {
		t.Errorf("settings = %+v, want the defaults", s)
	}
	if notice != "created "+path+" with the default settings" {
		t.Errorf("notice = %q", notice)
	}
	saved, found, err := config.LoadSettings(path)
	if err != nil || !found || !reflect.DeepEqual(saved, config.DefaultSettings()) {
		t.Fatalf("saved file: found=%v err=%v settings=%+v", found, err, saved)
	}

	writeProjectFile(t, filepath.Dir(path), "settings.json", `{"instructions":{"enabled":false}}`)
	s, notice, warnings, err = loadSettings(path)
	if err != nil || notice != "" || warnings != nil {
		t.Errorf("second start: notice=%q warnings=%v err=%v", notice, warnings, err)
	}
	if s.Instructions.Enabled {
		t.Error("expected the edited file to be used as is")
	}
}

func TestLoadSettings_UsesTheDefaultsWhenItCannotCreateTheFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	path := filepath.Join(dir, "settings.json")

	s, notice, warnings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, config.DefaultSettings()) || notice != "" {
		t.Errorf("settings = %+v, notice = %q", s, notice)
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "settings: could not create "+path+", using the defaults: ") {
		t.Errorf("warnings = %q", warnings)
	}
}

func TestLoadSettings_InvalidFileStopsStartup(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "settings.json", `{"instructions":{"enable":false}}`)
	if _, _, _, err := loadSettings(filepath.Join(dir, "settings.json")); err == nil {
		t.Error("expected an error")
	}
}

func TestLoadInstructions_OffReadsNothing(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "AGENTS.md", "rules")
	if err := os.Mkdir(filepath.Join(root, "CLAUDE.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	s := config.DefaultSettings().Instructions
	s.Enabled = false
	files, notice, warnings := loadInstructions(root, s)
	if files != nil || warnings != nil {
		t.Errorf("got %v, %v; want nothing loaded and no warnings", files, warnings)
	}
	if notice != "project instructions: off (settings.json)" {
		t.Errorf("notice = %q", notice)
	}
}

func TestLoadInstructions_OnLoadsTheConfiguredFiles(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "AGENTS.md", "rules")
	writeProjectFile(t, root, "CLAUDE.md", strings.Repeat("x", instructions.MaxFileBytes+1))
	writeProjectFile(t, root, "GEMINI.md", "not listed")

	files, notice, warnings := loadInstructions(root, config.InstructionSettings{Enabled: true, Files: []string{"AGENTS.md", "CLAUDE.md"}})
	if warnings != nil {
		t.Errorf("unexpected warnings %v", warnings)
	}
	if len(files) != 2 || files[0].Path != "AGENTS.md" || files[1].Path != "CLAUDE.md" {
		t.Errorf("files = %+v", files)
	}
	if notice != "project instructions: AGENTS.md, CLAUDE.md (truncated)" {
		t.Errorf("notice = %q", notice)
	}
}

func TestLoadInstructions_NothingFoundIsSilent(t *testing.T) {
	files, notice, warnings := loadInstructions(t.TempDir(), config.DefaultSettings().Instructions)
	if files != nil || notice != "" || warnings != nil {
		t.Errorf("got %v, %q, %v; want nothing", files, notice, warnings)
	}
}

func TestLoadInstructions_WarningsNameTheFeature(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "AGENTS.md"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, _, warnings := loadInstructions(root, config.DefaultSettings().Instructions)
	want := []string{"project instructions: skipped AGENTS.md: not a regular file"}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}
