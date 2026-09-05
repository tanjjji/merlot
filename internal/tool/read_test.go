package tool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTool(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "foo.txt")
	if err := os.WriteFile(path, []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := &ReadTool{WorkDir: dir}

	tests := []struct {
		name       string
		input      string
		wantErr    bool
		wantSubstr string
	}{
		{name: "reads whole file", input: `{"path":"foo.txt"}`, wantSubstr: "line2"},
		{name: "relative path resolved against workdir", input: `{"path":"foo.txt"}`, wantSubstr: "1\tline1"},
		{name: "offset skips lines", input: `{"path":"foo.txt","offset":2}`, wantSubstr: "line2"},
		{name: "limit caps lines", input: `{"path":"foo.txt","limit":1}`, wantSubstr: "line1"},
		{name: "missing path errors", input: `{}`, wantErr: true},
		{name: "nonexistent file errors", input: `{"path":"nope.txt"}`, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := tool.Execute(context.Background(), []byte(tc.input))
			if err != nil {
				t.Fatalf("unexpected go error: %v", err)
			}
			if res.IsError != tc.wantErr {
				t.Fatalf("IsError = %v, want %v (content: %s)", res.IsError, tc.wantErr, res.Content)
			}
			if tc.wantSubstr != "" && !strings.Contains(res.Content, tc.wantSubstr) {
				t.Errorf("content = %q, want substring %q", res.Content, tc.wantSubstr)
			}
		})
	}

	t.Run("offset excludes earlier lines", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"path":"foo.txt","offset":2}`))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(res.Content, "line1") {
			t.Errorf("expected line1 to be excluded, got %q", res.Content)
		}
	})

	t.Run("absolute path works directly", func(t *testing.T) {
		res, err := tool.Execute(context.Background(), []byte(`{"path":"`+path+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("unexpected error: %s", res.Content)
		}
	})
}
