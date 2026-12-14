package skills

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, dir, name, content string) string {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return skillDir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n# " + name + "\n\nDo the thing.\n"
}

func loadDirs(root string, dirs ...string) Result {
	return Load(root, []Source{{Scope: "project", Dirs: dirs}})
}

func names(skills []Skill) []string {
	var out []string
	for _, s := range skills {
		out = append(out, s.Name)
	}
	return out
}

func TestLoad_NothingConfiguredOrPresent(t *testing.T) {
	root := t.TempDir()
	if r := Load(root, nil); !reflect.DeepEqual(r, Result{}) {
		t.Errorf("no sources: got %+v", r)
	}
	if r := loadDirs(root); !reflect.DeepEqual(r, Result{}) {
		t.Errorf("no dirs: got %+v", r)
	}
	if r := loadDirs(root, ".claude/skills", "/does/not/exist"); !reflect.DeepEqual(r, Result{}) {
		t.Errorf("missing dirs: got %+v", r)
	}
}

func TestLoad_FindsSkillsInEverySourceInOrder(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	abs := t.TempDir()

	pdfDir := writeSkill(t, filepath.Join(root, ".claude/skills"), "pdf", skillFile("pdf", "Work with PDF files."))
	writeSkill(t, filepath.Join(root, ".claude/skills"), "csv", skillFile("csv", "Work with CSV files."))
	writeSkill(t, filepath.Join(home, ".agents/skills"), "review", skillFile("review", "Review a diff."))
	writeSkill(t, abs, "deploy", skillFile("deploy", "Ship it."))

	r := Load(root, []Source{
		{Scope: "project", Dirs: []string{".claude/skills"}},
		{Scope: "global", Dirs: []string{"~/.agents/skills", abs}},
	})
	if r.Warnings != nil || r.UserOnly != nil {
		t.Fatalf("unexpected warnings %v or user-only %v", r.Warnings, r.UserOnly)
	}
	if got, want := names(r.Skills), []string{"csv", "pdf", "review", "deploy"}; !reflect.DeepEqual(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	pdf := r.Skills[1]
	want := Skill{Name: "pdf", Description: "Work with PDF files.", Scope: "project", Path: filepath.Join(pdfDir, FileName), Dir: pdfDir}
	if pdf != want {
		t.Errorf("pdf = %+v, want %+v", pdf, want)
	}
	var scopes []string
	for _, sk := range r.Skills {
		scopes = append(scopes, sk.Scope)
	}
	if want := []string{"project", "project", "global", "global"}; !reflect.DeepEqual(scopes, want) {
		t.Errorf("scopes = %v, want %v", scopes, want)
	}
}

func TestLoad_IgnoresWhatIsNotASkill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "skills")
	writeSkill(t, dir, "real", skillFile("real", "A real skill."))
	writeSkill(t, dir, ".trash", skillFile("trashed", "Deleted."))
	writeSkill(t, filepath.Join(dir, "group"), "nested", skillFile("nested", "Two levels down."))
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("not a skill"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := loadDirs(root, "skills")
	if got := names(r.Skills); !reflect.DeepEqual(got, []string{"real"}) || r.Warnings != nil {
		t.Errorf("names = %v, warnings = %v; want only real", got, r.Warnings)
	}
}

func TestLoad_FollowsSymlinkedSkillsAndReadsEachFileOnce(t *testing.T) {
	root := t.TempDir()
	shared := writeSkill(t, filepath.Join(root, "agents"), "review", skillFile("review", "Review a diff."))
	if err := os.MkdirAll(filepath.Join(root, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(root, "claude", "review")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	r := loadDirs(root, "claude", "agents")
	if r.Warnings != nil {
		t.Fatalf("unexpected warnings %v", r.Warnings)
	}
	if len(r.Skills) != 1 || r.Skills[0].Dir != filepath.Join(root, "claude", "review") {
		t.Errorf("skills = %+v, want review once, through the first dir", r.Skills)
	}
}

func TestLoad_AnEarlierScopeOverridesALaterOne(t *testing.T) {
	root := t.TempDir()
	machine := t.TempDir()
	writeSkill(t, filepath.Join(root, "skills"), "review", skillFile("review", "Project review."))
	writeSkill(t, machine, "review", skillFile("review", "Machine review."))
	writeSkill(t, machine, "deploy", skillFile("deploy", "Ship it."))

	r := Load(root, []Source{
		{Scope: "project", Dirs: []string{"skills"}},
		{Scope: "global", Dirs: []string{machine}},
	})
	if len(r.Skills) != 2 || r.Skills[0].Description != "Project review." || r.Skills[0].Scope != "project" {
		t.Errorf("skills = %+v, want the project review and the global deploy", r.Skills)
	}
	if !reflect.DeepEqual(r.Overridden, []string{"review"}) {
		t.Errorf("overridden = %v, want review", r.Overridden)
	}
	if r.Warnings != nil {
		t.Errorf("an override across scopes is expected, got warnings %q", r.Warnings)
	}
}

func TestLoad_ANameClashWithinAScopeIsAWarning(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "a"), "review", skillFile("review", "First."))
	writeSkill(t, filepath.Join(root, "b"), "review", skillFile("review", "Second."))

	r := loadDirs(root, "a", "b")
	if len(r.Skills) != 1 || r.Skills[0].Description != "First." || r.Overridden != nil {
		t.Errorf("skills = %+v, overridden = %v; want only the first", r.Skills, r.Overridden)
	}
	want := []string{`skipped b/review/SKILL.md: a/review/SKILL.md already uses the name "review"`}
	if !reflect.DeepEqual(r.Warnings, want) {
		t.Errorf("warnings = %q, want %q", r.Warnings, want)
	}
}

func TestLoad_AFileReachedTwiceIsHandledOnce(t *testing.T) {
	root := t.TempDir()
	broken := writeSkill(t, filepath.Join(root, "agents"), "broken", "---\ndescription: no name\n---\n")
	user := writeSkill(t, filepath.Join(root, "agents"), "grill-me", "---\nname: grill-me\ndescription: Interview.\ndisable-model-invocation: true\n---\n")
	if err := os.MkdirAll(filepath.Join(root, "claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{broken, user} {
		if err := os.Symlink(target, filepath.Join(root, "claude", filepath.Base(target))); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}

	r := Load(root, []Source{{Scope: "global", Dirs: []string{"claude", "agents"}}})
	if len(r.Warnings) != 1 || !strings.HasPrefix(r.Warnings[0], "skipped claude/broken/SKILL.md:") {
		t.Errorf("warnings = %q, want one for the broken skill", r.Warnings)
	}
	if !reflect.DeepEqual(r.UserOnly, []string{"grill-me"}) {
		t.Errorf("user-only = %v, want grill-me once", r.UserOnly)
	}
}

func TestLoad_UserOnlySkillsAreKeptAwayFromTheModel(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, filepath.Join(root, "skills"), "grill-me", "---\nname: grill-me\ndescription: Interview me.\ndisable-model-invocation: true\n---\nAsk questions.\n")
	writeSkill(t, filepath.Join(root, "skills"), "review", "---\nname: review\ndescription: Review.\ndisable-model-invocation: false\n---\n")

	r := loadDirs(root, "skills")
	if got := names(r.Skills); !reflect.DeepEqual(got, []string{"review"}) {
		t.Errorf("model skills = %v, want only review", got)
	}
	if !reflect.DeepEqual(r.UserOnly, []string{"grill-me"}) {
		t.Errorf("user-only = %v, want grill-me", r.UserOnly)
	}
}

func TestLoad_WarnsAboutBrokenSkills(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "skills")
	writeSkill(t, dir, "no-frontmatter", "# Just markdown\n")
	writeSkill(t, dir, "unclosed", "---\nname: unclosed\ndescription: never closed\n")
	writeSkill(t, dir, "no-name", "---\ndescription: Something.\n---\n")
	writeSkill(t, dir, "no-description", "---\nname: no-description\n---\n")
	writeSkill(t, dir, "bad-name", skillFile("Bad_Name", "Something."))
	writeSkill(t, dir, "long", skillFile("long", strings.Repeat("x", MaxDescriptionLength+1)))
	writeSkill(t, dir, "bad-quote", skillFile("bad-quote", `"never closed`))
	if err := os.MkdirAll(filepath.Join(dir, "dir-file", FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	writeSkill(t, dir, "fine", skillFile("fine", "Still loads."))

	r := loadDirs(root, "skills")
	if got := names(r.Skills); !reflect.DeepEqual(got, []string{"fine"}) {
		t.Errorf("names = %v, want only fine", got)
	}
	want := []string{
		`skipped skills/bad-name/SKILL.md: name "Bad_Name" must be up to 64 lowercase letters, digits and hyphens`,
		`skipped skills/bad-quote/SKILL.md: frontmatter description: unterminated or invalid double-quoted value`,
		`skipped skills/dir-file/SKILL.md: not a regular file`,
		`skipped skills/long/SKILL.md: description is longer than 1024 characters`,
		`skipped skills/no-description/SKILL.md: frontmatter has no description`,
		`skipped skills/no-frontmatter/SKILL.md: SKILL.md does not start with a --- frontmatter block`,
		`skipped skills/no-name/SKILL.md: frontmatter has no name`,
		`skipped skills/unclosed/SKILL.md: frontmatter block is not closed with ---`,
	}
	if !reflect.DeepEqual(r.Warnings, want) {
		t.Errorf("warnings =\n%s\nwant\n%s", strings.Join(r.Warnings, "\n"), strings.Join(want, "\n"))
	}
}

func TestLoad_WarnsAboutUnreadableFiles(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read any file")
	}
	root := t.TempDir()
	dir := writeSkill(t, filepath.Join(root, "skills"), "secret", skillFile("secret", "Hidden."))
	if err := os.Chmod(filepath.Join(dir, FileName), 0); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(root, "locked")
	writeSkill(t, locked, "inside", skillFile("inside", "Unreachable."))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })

	r := loadDirs(root, "skills", "locked")
	want := []string{
		"skipped skills/secret/SKILL.md: permission denied",
		"skipped locked: permission denied",
	}
	if r.Skills != nil || !reflect.DeepEqual(r.Warnings, want) {
		t.Errorf("skills = %v, warnings = %q; want %q", r.Skills, r.Warnings, want)
	}
}

func TestFrontmatter_ValueForms(t *testing.T) {
	cases := []struct {
		name, header, want string
	}{
		{"plain", `description: Review the diff.`, "Review the diff."},
		{"plain with comment", `description: Review it # for now`, "Review it"},
		{"plain keeps colons and hashes", `description: Use when: C# code`, "Use when: C# code"},
		{"double quoted with escapes", `description: "Asks to \"review since X\"."`, `Asks to "review since X".`},
		{"double quoted with comment", `description: "Quoted" # note`, "Quoted"},
		{"single quoted", `description: 'It''s fine: really'`, "It's fine: really"},
		{"folded block", "description: >-\n  First line\n  second line.\n", "First line second line."},
		{"literal block", "description: |\n  One.\n\n  Two.\n", "One. Two."},
		{"plain continued", "description: Starts here\n  and goes on.", "Starts here and goes on."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			content := "---\nname: probe\n" + tc.header + "\nmetadata:\n  owner: someone\ntags:\n- a\n---\nbody\n"
			writeSkill(t, filepath.Join(root, "skills"), "probe", content)

			r := loadDirs(root, "skills")
			if len(r.Skills) != 1 {
				t.Fatalf("skills = %+v, warnings = %v", r.Skills, r.Warnings)
			}
			if got := r.Skills[0].Description; got != tc.want {
				t.Errorf("description = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFrontmatter_IgnoresOtherKeys(t *testing.T) {
	root := t.TempDir()
	content := "\uFEFF---\r\nname: probe\r\nargument-hint: \"never closed\r\nallowed-tools: [Bash, Read]\r\ndescription: Works with CRLF.\r\n---\r\nbody\r\n"
	writeSkill(t, filepath.Join(root, "skills"), "probe", content)

	r := loadDirs(root, "skills")
	if len(r.Skills) != 1 || r.Skills[0].Description != "Works with CRLF." {
		t.Errorf("skills = %+v, warnings = %v", r.Skills, r.Warnings)
	}
}

func TestSkill_BodyIsReadWithoutTheFrontmatter(t *testing.T) {
	root := t.TempDir()
	dir := writeSkill(t, filepath.Join(root, "skills"), "pdf", skillFile("pdf", "PDFs."))
	s := Skill{Name: "pdf", Path: filepath.Join(dir, FileName), Dir: dir}

	body, err := s.Body()
	if err != nil {
		t.Fatal(err)
	}
	if body != "# pdf\n\nDo the thing." {
		t.Errorf("body = %q", body)
	}

	if err := os.WriteFile(s.Path, []byte(skillFile("pdf", "PDFs.")+"Edited after startup.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if body, _ := s.Body(); !strings.HasSuffix(body, "Edited after startup.") {
		t.Errorf("body was not re-read: %q", body)
	}
}
