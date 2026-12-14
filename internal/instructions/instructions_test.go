package instructions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

var defaultNames = []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md"}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func paths(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

func TestLoad_NothingPresent(t *testing.T) {
	files, warnings := Load(t.TempDir(), defaultNames)
	if files != nil || warnings != nil {
		t.Errorf("got %v, %v; want nothing", files, warnings)
	}
}

func TestLoad_FollowsTheOrderOfTheNames(t *testing.T) {
	root := t.TempDir()
	write(t, root, "CLAUDE.local.md", "local")
	write(t, root, "CLAUDE.md", "claude")
	write(t, root, ".claude/CLAUDE.md", "nested claude")
	write(t, root, "AGENTS.md", "  agents\n\n")

	files, warnings := Load(root, defaultNames)
	if warnings != nil {
		t.Fatalf("unexpected warnings %v", warnings)
	}
	want := []File{
		{Path: "AGENTS.md", Content: "agents"},
		{Path: "CLAUDE.md", Content: "claude"},
		{Path: ".claude/CLAUDE.md", Content: "nested claude"},
		{Path: "CLAUDE.local.md", Content: "local"},
	}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("files = %+v, want %+v", files, want)
	}
}

func TestLoad_ReadsOnlyTheListedNames(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/AGENTS.md", "nested")
	write(t, root, "README.md", "readme")
	write(t, root, "CLAUDE.md", "claude")

	files, _ := Load(root, []string{"CLAUDE.md"})
	if got := paths(files); !reflect.DeepEqual(got, []string{"CLAUDE.md"}) {
		t.Errorf("paths = %v, want only CLAUDE.md", got)
	}
}

func TestLoad_SymlinkToALoadedFileIsReadOnce(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", "shared rules")
	if err := os.Symlink("AGENTS.md", filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	files, warnings := Load(root, defaultNames)
	if warnings != nil {
		t.Fatalf("unexpected warnings %v", warnings)
	}
	if got := paths(files); !reflect.DeepEqual(got, []string{"AGENTS.md"}) {
		t.Errorf("paths = %v, want only AGENTS.md", got)
	}
}

func TestLoad_IdenticalCopiesAreReadOnce(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", "same rules")
	write(t, root, "CLAUDE.md", "same rules\n")

	files, _ := Load(root, defaultNames)
	if got := paths(files); !reflect.DeepEqual(got, []string{"AGENTS.md"}) {
		t.Errorf("paths = %v, want only AGENTS.md", got)
	}
}

func TestLoad_SkipsEmptyFilesAndBrokenSymlinks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", " \n\t\n")
	if err := os.Symlink("missing.md", filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	files, warnings := Load(root, defaultNames)
	if files != nil || warnings != nil {
		t.Errorf("got %v, %v; want nothing", files, warnings)
	}
}

func TestLoad_WarnsAboutWhatItCannotRead(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "CLAUDE.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, "AGENTS.md", "rules")
	write(t, root, "CLAUDE.local.md", "secret")
	if err := os.Chmod(filepath.Join(root, "CLAUDE.local.md"), 0); err != nil {
		t.Fatal(err)
	}

	files, warnings := Load(root, defaultNames)
	if got := paths(files); !reflect.DeepEqual(got, []string{"AGENTS.md"}) {
		t.Errorf("paths = %v, want only AGENTS.md", got)
	}
	want := []string{"skipped CLAUDE.md: not a regular file"}
	if os.Getuid() != 0 {
		want = append(want, "skipped CLAUDE.local.md: permission denied")
	}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}

func TestLoad_TruncatesLargeFilesOnARuneBoundary(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", strings.Repeat("a", MaxFileBytes-1)+"é"+strings.Repeat("b", 100))

	files, _ := Load(root, defaultNames)
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1", len(files))
	}
	f := files[0]
	if !f.Truncated {
		t.Error("expected the file to be marked as truncated")
	}
	if !utf8.ValidString(f.Content) {
		t.Error("truncated content is not valid UTF-8")
	}
	body, marker, ok := strings.Cut(f.Content, "\n\n[truncated at 32000 bytes")
	if !ok || !strings.HasSuffix(marker, "read the file for the rest]") {
		t.Fatalf("missing truncation marker in %q", f.Content[len(f.Content)-80:])
	}
	if body != strings.Repeat("a", MaxFileBytes-1) {
		t.Errorf("kept %d bytes before the marker, want %d", len(body), MaxFileBytes-1)
	}
}

func TestLoad_ReplacesInvalidUTF8(t *testing.T) {
	root := t.TempDir()
	write(t, root, "AGENTS.md", "ok \xff\xfe end")

	files, _ := Load(root, defaultNames)
	if len(files) != 1 || files[0].Content != "ok � end" {
		t.Errorf("files = %+v", files)
	}
}
