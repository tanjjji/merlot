package tool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGlobTool(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)

	older := filepath.Join(dir, "old.go")
	newer := filepath.Join(dir, "sub", "new.go")
	os.WriteFile(older, []byte("x"), 0o644)
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(newer, []byte("y"), 0o644)
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("z"), 0o644)

	tool := &GlobTool{WorkDir: dir}

	t.Run("matches recursively with **", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"**/*.go"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		if !strings.Contains(res.Content, "old.go") || !strings.Contains(res.Content, "new.go") {
			t.Errorf("expected both .go files, got:\n%s", res.Content)
		}
		if strings.Contains(res.Content, "readme.md") {
			t.Errorf("did not expect readme.md, got:\n%s", res.Content)
		}
	})

	t.Run("orders by most recently modified first", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"**/*.go"}`))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(res.Content), "\n")
		if len(lines) != 2 {
			t.Fatalf("expected 2 results, got %d: %v", len(lines), lines)
		}
		if !strings.Contains(lines[0], "new.go") {
			t.Errorf("expected newer file first, got %v", lines)
		}
	})

	t.Run("no matches", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"pattern":"**/*.rs"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.Content != "no matches" {
			t.Errorf("content = %q, want %q", res.Content, "no matches")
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
