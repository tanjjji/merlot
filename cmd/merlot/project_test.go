package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/instructions"
	"github.com/tanjjji/merlot/internal/skills"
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

func writeSkill(t *testing.T, dir, name, frontmatter string) {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, skillDir, "SKILL.md", "---\n"+frontmatter+"\n---\nbody\n")
}

func skillsProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".claude", "skills")
	writeSkill(t, dir, "pdf", "name: pdf\ndescription: Work with PDF files.")
	writeSkill(t, dir, "review", "name: review\ndescription: Review a diff.")
	writeSkill(t, dir, "grill-me", "name: grill-me\ndescription: Interview me.\ndisable-model-invocation: true")
	writeSkill(t, dir, "broken", "description: no name")
	return root
}

func skillsHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".agents", "skills")
	writeSkill(t, dir, "deploy", "name: deploy\ndescription: Ship it.")
	writeSkill(t, dir, "review", "name: review\ndescription: Machine-wide review.")
	writeSkill(t, dir, "bad", "name: Bad\ndescription: Invalid name.")
}

func skillNames(found []skills.Skill) []string {
	var out []string
	for _, sk := range found {
		out = append(out, sk.Name+"@"+sk.Scope)
	}
	return out
}

func TestLoadSkills_OffReadsNothing(t *testing.T) {
	skillsHome(t)
	s := config.DefaultSettings().Skills
	s.Enabled = false
	found, notice, warnings := loadSkills(skillsProject(t), s)
	if found != nil || warnings != nil {
		t.Errorf("got %v, %v; want nothing loaded and no warnings", found, warnings)
	}
	if notice != "skills: off (settings.json)" {
		t.Errorf("notice = %q", notice)
	}
}

func TestLoadSkills_Scopes(t *testing.T) {
	const (
		projectWarning = "skills: skipped .claude/skills/broken/SKILL.md: frontmatter has no name"
		globalWarning  = `skills: skipped ~/.agents/skills/bad/SKILL.md: name "Bad" must be up to 64 lowercase letters, digits and hyphens`
	)
	cases := []struct {
		name            string
		project, global bool
		found           []string
		notice          string
		warnings        []string
	}{
		{
			name: "both", project: true, global: true,
			found:    []string{"pdf@project", "review@project", "deploy@global"},
			notice:   "skills: pdf, review (project) · deploy (global) · global overridden by project: review · user-only, skipped: grill-me",
			warnings: []string{projectWarning, globalWarning},
		},
		{
			name: "project only", project: true,
			found:    []string{"pdf@project", "review@project"},
			notice:   "skills: pdf, review (project) · user-only, skipped: grill-me · global off (settings.json)",
			warnings: []string{projectWarning},
		},
		{
			name: "global only", global: true,
			found:    []string{"deploy@global", "review@global"},
			notice:   "skills: deploy, review (global) · project off (settings.json)",
			warnings: []string{globalWarning},
		},
		{
			name:   "neither",
			notice: "skills: project off (settings.json) · global off (settings.json)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			skillsHome(t)
			s := config.DefaultSettings().Skills
			s.Project.Enabled = tc.project
			s.Global.Enabled = tc.global

			found, notice, warnings := loadSkills(skillsProject(t), s)
			if got := skillNames(found); !reflect.DeepEqual(got, tc.found) {
				t.Errorf("found = %v, want %v", got, tc.found)
			}
			if notice != tc.notice {
				t.Errorf("notice = %q\nwant     %q", notice, tc.notice)
			}
			if !reflect.DeepEqual(warnings, tc.warnings) {
				t.Errorf("warnings =\n%s\nwant\n%s", strings.Join(warnings, "\n"), strings.Join(tc.warnings, "\n"))
			}
		})
	}
}

func TestLoadSkills_NothingFoundIsSilent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	found, notice, warnings := loadSkills(t.TempDir(), config.DefaultSettings().Skills)
	if found != nil || notice != "" || warnings != nil {
		t.Errorf("got %v, %q, %v; want nothing", found, notice, warnings)
	}
}

func TestNewTools_RegistersSkillOnlyWhenThereAreSkills(t *testing.T) {
	toolNames := func(found []skills.Skill) []string {
		var out []string
		for _, d := range newTools(t.TempDir(), found).Definitions() {
			out = append(out, d.Name)
		}
		return out
	}
	if got := toolNames(nil); !reflect.DeepEqual(got, []string{"Bash"}) {
		t.Errorf("without skills: tools = %v, want only Bash", got)
	}
	if got := toolNames([]skills.Skill{{Name: "pdf"}}); !reflect.DeepEqual(got, []string{"Bash", "Skill"}) {
		t.Errorf("with skills: tools = %v, want Bash and Skill", got)
	}
}

func setupFor(t *testing.T, root string, s config.Settings) agent.Setup {
	t.Helper()
	files, _, _ := loadInstructions(root, s.Instructions)
	found, _, _ := loadSkills(root, s.Skills)
	return describeSetup(root, s, files, found, newTools(root, found))
}

func TestDescribeSetup_ListsOnlyContextFilesThatExist(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	writeProjectFile(t, root, "AGENTS.md", "rules")
	writeProjectFile(t, root, "GEMINI.md", "gemini rules")
	if err := os.Symlink("AGENTS.md", filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		edit func(*config.InstructionSettings)
		want []agent.Check
	}{
		{
			name: "on",
			edit: func(*config.InstructionSettings) {},
			want: []agent.Check{{Name: "AGENTS.md", Loaded: true}, {Name: "GEMINI.md", Loaded: true}},
		},
		{
			name: "off",
			edit: func(s *config.InstructionSettings) { s.Enabled = false },
			want: []agent.Check{{Name: "AGENTS.md", Off: true}, {Name: "GEMINI.md", Off: true}},
		},
		{
			name: "left out of the list",
			edit: func(s *config.InstructionSettings) { s.Files = []string{"AGENTS.md"} },
			want: []agent.Check{{Name: "AGENTS.md", Loaded: true}, {Name: "GEMINI.md", Off: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := config.DefaultSettings()
			tc.edit(&s.Instructions)
			if got := setupFor(t, root, s).Instructions; !reflect.DeepEqual(got, tc.want) {
				t.Errorf("instructions = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDescribeSetup_ListsOnlySkillScopesThatHaveSkills(t *testing.T) {
	project := []string{"pdf", "review"}
	global := []string{"deploy"}
	cases := []struct {
		name   string
		edit   func(*config.SkillSettings)
		skills []agent.Check
		tools  []agent.Check
	}{
		{
			name: "on",
			edit: func(*config.SkillSettings) {},
			skills: []agent.Check{
				{Name: "project", Loaded: true, Items: project},
				{Name: "global", Loaded: true, Items: global},
			},
			tools: []agent.Check{{Name: "Bash", Loaded: true}, {Name: "Skill", Loaded: true}},
		},
		{
			name: "global off",
			edit: func(s *config.SkillSettings) { s.Global.Enabled = false },
			skills: []agent.Check{
				{Name: "project", Loaded: true, Items: project},
				{Name: "global", Off: true, Items: []string{"deploy", "review"}},
			},
			tools: []agent.Check{{Name: "Bash", Loaded: true}, {Name: "Skill", Loaded: true}},
		},
		{
			name: "off",
			edit: func(s *config.SkillSettings) { s.Enabled = false },
			skills: []agent.Check{
				{Name: "project", Off: true, Items: project},
				{Name: "global", Off: true, Items: []string{"deploy", "review"}},
			},
			tools: []agent.Check{{Name: "Bash", Loaded: true}, {Name: "Skill", Off: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			skillsHome(t)
			s := config.DefaultSettings()
			tc.edit(&s.Skills)

			got := setupFor(t, skillsProject(t), s)
			if !reflect.DeepEqual(got.Skills, tc.skills) {
				t.Errorf("skills = %+v, want %+v", got.Skills, tc.skills)
			}
			if !reflect.DeepEqual(got.Tools, tc.tools) {
				t.Errorf("tools = %+v, want %+v", got.Tools, tc.tools)
			}
		})
	}
}

func TestDescribeSetup_LeavesOutWhatDoesNotExist(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Setenv("HOME", t.TempDir())
		s := config.DefaultSettings()
		s.Instructions.Enabled = enabled
		s.Skills.Enabled = enabled

		got := setupFor(t, t.TempDir(), s)
		want := agent.Setup{Tools: []agent.Check{{Name: "Bash", Loaded: true}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("enabled=%v: setup = %+v, want only Bash", enabled, got)
		}
	}
}

func TestStartSessions(t *testing.T) {
	root := t.TempDir()

	w, notice := startSessions(root, "/work/repo", config.SessionSettings{Enabled: false})
	if w != nil || notice != "sessions: off (settings.json)" {
		t.Errorf("off: writer=%v notice=%q", w, notice)
	}

	w, notice = startSessions(root, "/work/repo", config.SessionSettings{Enabled: true})
	if w == nil {
		t.Fatal("on: expected a writer")
	}
	if want := filepath.Join(root, "-work-repo"); w.Dir() != want || notice != "sessions: saved in "+want {
		t.Errorf("on: dir=%q notice=%q, want %q", w.Dir(), notice, want)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("expected nothing created before the first message, got %d entries", len(entries))
	}
}
