package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

const maxGlobResults = 100

type GlobTool struct {
	WorkDir string
}

type globInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path,omitempty"`
}

func (t *GlobTool) Name() string { return "Glob" }
func (t *GlobTool) Description() string {
	return "Find files matching a glob pattern (supports **), most recently modified first."
}

func (t *GlobTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "Glob pattern, e.g. '**/*.go'."},
			"path": {"type": "string", "description": "Directory to search under. Defaults to the working directory."}
		},
		"required": ["pattern"]
	}`)
}

func (t *GlobTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in globInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Pattern == "" {
		return ErrorResultf("pattern is required"), nil
	}

	base := resolvePath(t.WorkDir, ".")
	if in.Path != "" {
		base = resolvePath(t.WorkDir, in.Path)
	}

	fullPattern := filepath.ToSlash(filepath.Join(base, in.Pattern))
	matches, err := doublestar.FilepathGlob(fullPattern)
	if err != nil {
		return ErrorResultf("invalid pattern: %v", err), nil
	}
	if len(matches) == 0 {
		return Result{Content: "no matches"}, nil
	}

	type entry struct {
		path    string
		modTime int64
	}
	entries := make([]entry, 0, len(matches))
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		if info.IsDir() {
			continue
		}
		entries = append(entries, entry{path: m, modTime: info.ModTime().UnixNano()})
	}

	sort.Slice(entries, func(i, j int) bool { return entries[i].modTime > entries[j].modTime })

	if len(entries) > maxGlobResults {
		entries = entries[:maxGlobResults]
	}

	var sb strings.Builder
	for _, e := range entries {
		sb.WriteString(e.path)
		sb.WriteString("\n")
	}

	return Result{Content: sb.String()}, nil
}
