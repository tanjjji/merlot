package tool

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

const defaultReadLimit = 2000

type ReadTool struct {
	WorkDir string
}

type readInput struct {
	Path   string `json:"path"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (t *ReadTool) Name() string        { return "Read" }
func (t *ReadTool) Description() string { return "Read a file from the filesystem, with line numbers." }

func (t *ReadTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Path to the file, absolute or relative to the working directory."},
			"offset": {"type": "integer", "description": "1-based line number to start reading from."},
			"limit": {"type": "integer", "description": "Maximum number of lines to read."}
		},
		"required": ["path"]
	}`)
}

func (t *ReadTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in readInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Path == "" {
		return ErrorResultf("path is required"), nil
	}

	path := resolvePath(t.WorkDir, in.Path)
	f, err := os.Open(path)
	if err != nil {
		return ErrorResultf("could not open %s: %v", path, err), nil
	}
	defer f.Close()

	offset := in.Offset
	if offset < 1 {
		offset = 1
	}
	limit := in.Limit
	if limit <= 0 {
		limit = defaultReadLimit
	}

	var sb strings.Builder
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	linesWritten := 0
	for scanner.Scan() {
		lineNo++
		if lineNo < offset {
			continue
		}
		if linesWritten >= limit {
			break
		}
		fmt.Fprintf(&sb, "%6d\t%s\n", lineNo, scanner.Text())
		linesWritten++
	}
	if err := scanner.Err(); err != nil {
		return ErrorResultf("error reading %s: %v", path, err), nil
	}

	if linesWritten == 0 {
		return ErrorResultf("file %s exists but is empty (or offset %d is past the end)", path, offset), nil
	}

	return Result{Content: sb.String()}, nil
}
