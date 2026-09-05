package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
)

type WriteTool struct {
	WorkDir string
}

type writeInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (t *WriteTool) Name() string { return "Write" }
func (t *WriteTool) Description() string {
	return "Create or overwrite a file with the given content."
}

func (t *WriteTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Path to the file, absolute or relative to the working directory."},
			"content": {"type": "string", "description": "Full content to write to the file."}
		},
		"required": ["path", "content"]
	}`)
}

func (t *WriteTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in writeInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Path == "" {
		return ErrorResultf("path is required"), nil
	}

	path := resolvePath(t.WorkDir, in.Path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return ErrorResultf("could not create parent directories for %s: %v", path, err), nil
	}
	if err := os.WriteFile(path, []byte(in.Content), 0o644); err != nil {
		return ErrorResultf("could not write %s: %v", path, err), nil
	}

	return Result{Content: "wrote " + path}, nil
}
