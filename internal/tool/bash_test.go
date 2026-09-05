package tool

import (
	"context"
	"strings"
	"testing"
)

func TestBashTool(t *testing.T) {
	dir := t.TempDir()
	tool := &BashTool{WorkDir: dir}

	t.Run("captures stdout", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"command":"echo hi"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
		if strings.TrimSpace(res.Content) != "hi" {
			t.Errorf("content = %q, want %q", res.Content, "hi")
		}
	})

	t.Run("runs in the working directory", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"command":"pwd"}`))
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(res.Content) != dir {
			t.Errorf("pwd = %q, want %q", strings.TrimSpace(res.Content), dir)
		}
	})

	t.Run("nonzero exit is an error result", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"command":"exit 3"}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result for nonzero exit")
		}
		if !strings.Contains(res.Content, "exit status 3") {
			t.Errorf("content = %q, want mention of exit status 3", res.Content)
		}
	})

	t.Run("timeout is enforced", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"command":"sleep 5","timeout_ms":50}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result for timeout")
		}
		if !strings.Contains(res.Content, "timed out") {
			t.Errorf("content = %q, want mention of timeout", res.Content)
		}
	})

	t.Run("output is truncated past the limit", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"command":"yes x | head -c 50000"}`))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Content) > maxBashOutputBytes+200 {
			t.Errorf("content length = %d, expected truncation near %d", len(res.Content), maxBashOutputBytes)
		}
		if !strings.Contains(res.Content, "truncated") {
			t.Error("expected truncation notice in content")
		}
	})

	t.Run("missing command errors", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}
