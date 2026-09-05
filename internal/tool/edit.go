package tool

import (
	"context"
	"encoding/json"
	"os"
	"strings"
)

type EditTool struct {
	WorkDir string
}

type editInput struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all,omitempty"`
}

func (t *EditTool) Name() string { return "Edit" }
func (t *EditTool) Description() string {
	return "Replace an exact string match in a file with a new string."
}

func (t *EditTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Path to the file, absolute or relative to the working directory."},
			"old_string": {"type": "string", "description": "Exact text to replace."},
			"new_string": {"type": "string", "description": "Text to replace it with."},
			"replace_all": {"type": "boolean", "description": "Replace every occurrence instead of requiring a unique match."}
		},
		"required": ["path", "old_string", "new_string"]
	}`)
}

func (t *EditTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in editInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Path == "" {
		return ErrorResultf("path is required"), nil
	}
	if in.OldString == in.NewString {
		return ErrorResultf("old_string and new_string are identical"), nil
	}

	path := resolvePath(t.WorkDir, in.Path)
	data, err := os.ReadFile(path)
	if err != nil {
		return ErrorResultf("could not read %s: %v", path, err), nil
	}
	content := string(data)

	count := strings.Count(content, in.OldString)
	if count == 0 {
		return ErrorResultf("old_string not found in %s", path), nil
	}
	if count > 1 && !in.ReplaceAll {
		return ErrorResultf("old_string matches %d locations in %s; pass replace_all or provide more context to make it unique", count, path), nil
	}

	var newContent string
	if in.ReplaceAll {
		newContent = strings.ReplaceAll(content, in.OldString, in.NewString)
	} else {
		newContent = strings.Replace(content, in.OldString, in.NewString, 1)
	}

	if err := os.WriteFile(path, []byte(newContent), 0o644); err != nil {
		return ErrorResultf("could not write %s: %v", path, err), nil
	}

	return Result{Content: "edited " + path}, nil
}
