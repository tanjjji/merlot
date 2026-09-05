package tool

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteTool(t *testing.T) {
	dir := t.TempDir()
	tool := &WriteTool{WorkDir: dir}

	t.Run("creates a new file", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"path":"new.txt","content":"hello"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		data, err := os.ReadFile(filepath.Join(dir, "new.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "hello" {
			t.Errorf("content = %q, want %q", data, "hello")
		}
	})

	t.Run("overwrites an existing file", func(t *testing.T) {
		path := filepath.Join(dir, "existing.txt")
		os.WriteFile(path, []byte("old"), 0o644)

		_, err := tool.Execute(context.Background(), []byte(`{"path":"existing.txt","content":"new"}`))
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(path)
		if string(data) != "new" {
			t.Errorf("content = %q, want %q", data, "new")
		}
	})

	t.Run("creates parent directories", func(t *testing.T) {
		_, err := tool.Execute(context.Background(), []byte(`{"path":"nested/dir/file.txt","content":"x"}`))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "nested", "dir", "file.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "x" {
			t.Errorf("content = %q, want %q", data, "x")
		}
	})

	t.Run("missing path errors", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"content":"x"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}
