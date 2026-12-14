package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func sourceTree(t *testing.T, gomod string, withGit bool) (root, file string) {
	t.Helper()
	root = t.TempDir()
	file = filepath.Join(root, "cmd", "merlot", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "go.mod", gomod)
	writeProjectFile(t, filepath.Dir(file), "main.go", "package main\n")
	if withGit {
		if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, file
}

func TestFindSourceRepo(t *testing.T) {
	const module = "github.com/tanjjji/merlot"

	t.Run("git checkout of the module", func(t *testing.T) {
		root, file := sourceTree(t, "module "+module+"\n\ngo 1.25.0\n", true)
		got, ok := findSourceRepo(file, module)
		if !ok || got != root {
			t.Errorf("got %q, %v; want %q, true", got, ok, root)
		}
	})

	t.Run("quoted module path", func(t *testing.T) {
		root, file := sourceTree(t, "// merlot\nmodule \""+module+"\" // main\n", true)
		if got, ok := findSourceRepo(file, module); !ok || got != root {
			t.Errorf("got %q, %v; want %q, true", got, ok, root)
		}
	})

	t.Run("module cache without .git", func(t *testing.T) {
		_, file := sourceTree(t, "module "+module+"\n", false)
		if got, ok := findSourceRepo(file, module); ok {
			t.Errorf("got %q; want no repo", got)
		}
	})

	t.Run("another module", func(t *testing.T) {
		_, file := sourceTree(t, "module example.com/other\n", true)
		if got, ok := findSourceRepo(file, module); ok {
			t.Errorf("got %q; want no repo", got)
		}
	})

	t.Run("trimmed path", func(t *testing.T) {
		if got, ok := findSourceRepo(module+"/cmd/merlot/source.go", module); ok {
			t.Errorf("got %q; want no repo", got)
		}
	})

	t.Run("source no longer on disk", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "gone", "cmd", "merlot", "main.go")
		if got, ok := findSourceRepo(file, module); ok {
			t.Errorf("got %q; want no repo", got)
		}
	})
}

func TestSettingsDir_UsesTheRepoWhenBuiltFromSource(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	if !filepath.IsAbs(file) {
		t.Skip("built with -trimpath")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Dir(filepath.Dir(wd))
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		t.Skip("not running from a git checkout")
	}

	if got, want := settingsDir("/config/merlot"), filepath.Join(repo, ".merlot"); got != want {
		t.Errorf("settings dir = %q, want %q", got, want)
	}
}
