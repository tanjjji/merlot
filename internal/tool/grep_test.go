package tool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGrepTool(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("package main\nfunc Foo() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("Foo appears here too\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "c.go"), []byte("package sub\n// Foo reference\n"), 0o644)

	tool := &GrepTool{WorkDir: dir}

	t.Run("finds matches across files", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"Foo"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		for _, want := range []string{"a.go", "b.txt", "sub/c.go"} {
			if !strings.Contains(res.Content, want) {
				t.Errorf("expected match from %s, got:\n%s", want, res.Content)
			}
		}
	})

	t.Run("glob filters which files are searched", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"Foo","glob":"**/*.go"}`))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(res.Content, "b.txt") {
			t.Errorf("expected b.txt to be excluded by glob, got:\n%s", res.Content)
		}
		if !strings.Contains(res.Content, "a.go") {
			t.Errorf("expected a.go to match, got:\n%s", res.Content)
		}
	})

	t.Run("no matches", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"NoSuchThing"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.Content != "no matches" {
			t.Errorf("content = %q, want %q", res.Content, "no matches")
		}
	})

	t.Run("invalid regex errors", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"("}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result for invalid regex")
		}
	})

	t.Run("missing pattern errors", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}
