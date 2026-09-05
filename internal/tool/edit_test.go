package tool

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestEditTool(t *testing.T) {
	dir := t.TempDir()
	tool := &EditTool{WorkDir: dir}

	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	t.Run("replaces a unique match", func(t *testing.T) {
		write("a.txt", "hello world")
		res, err := tool.Execute(context.Background(), []byte(`{"path":"a.txt","old_string":"world","new_string":"there"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		if got := read(filepath.Join(dir, "a.txt")); got != "hello there" {
			t.Errorf("content = %q, want %q", got, "hello there")
		}
	})

	t.Run("fails when old_string not found", func(t *testing.T) {
		write("b.txt", "hello world")
		res, err := tool.Execute(context.Background(), []byte(`{"path":"b.txt","old_string":"nope","new_string":"x"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result")
		}
	})

	t.Run("fails on ambiguous match without replace_all", func(t *testing.T) {
		write("c.txt", "foo foo foo")
		res, err := tool.Execute(context.Background(), []byte(`{"path":"c.txt","old_string":"foo","new_string":"bar"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result for ambiguous match")
		}
	})

	t.Run("replace_all replaces every occurrence", func(t *testing.T) {
		write("d.txt", "foo foo foo")
		res, err := tool.Execute(context.Background(), []byte(`{"path":"d.txt","old_string":"foo","new_string":"bar","replace_all":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		if got := read(filepath.Join(dir, "d.txt")); got != "bar bar bar" {
			t.Errorf("content = %q, want %q", got, "bar bar bar")
		}
	})

	t.Run("identical old and new string errors", func(t *testing.T) {
		write("e.txt", "same")
		res, err := tool.Execute(context.Background(), []byte(`{"path":"e.txt","old_string":"same","new_string":"same"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}
