package config

import (
	"os"
	"path/filepath"
	"testing"
)

func sourceTree(t *testing.T, gomod string, withGit bool) (root, file string) {
	t.Helper()
	root = t.TempDir()
	file = filepath.Join(root, "cmd", "merlot", "main.go")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "go.mod"), gomod)
	writeFile(t, file, "package main\n")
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
