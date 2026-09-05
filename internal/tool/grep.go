package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

const maxGrepMatches = 200

type GrepTool struct {
	WorkDir string
}

type grepInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path,omitempty"`
	Glob    string `json:"glob,omitempty"`
}

func (t *GrepTool) Name() string { return "Grep" }
func (t *GrepTool) Description() string {
	return "Search file contents for a regular expression, optionally scoped to a path or glob."
}

func (t *GrepTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "RE2 regular expression to search for."},
			"path": {"type": "string", "description": "Directory to search under. Defaults to the working directory."},
			"glob": {"type": "string", "description": "Only search files matching this glob, e.g. '**/*.go'."}
		},
		"required": ["pattern"]
	}`)
}

func isProbablyBinary(sample []byte) bool {
	return bytes.IndexByte(sample, 0) != -1
}

func (t *GrepTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in grepInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Pattern == "" {
		return ErrorResultf("pattern is required"), nil
	}

	re, err := regexp.Compile(in.Pattern)
	if err != nil {
		return ErrorResultf("invalid pattern: %v", err), nil
	}

	root := resolvePath(t.WorkDir, ".")
	if in.Path != "" {
		root = resolvePath(t.WorkDir, in.Path)
	}

	var sb strings.Builder
	matches := 0

	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil // skip unreadable entries
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if matches >= maxGrepMatches {
			return filepath.SkipAll
		}

		if in.Glob != "" {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			ok, _ := doublestar.Match(in.Glob, filepath.ToSlash(rel))
			if !ok {
				return nil
			}
		}

		f, openErr := os.Open(path)
		if openErr != nil {
			return nil
		}
		defer f.Close()

		var sample [512]byte
		n, _ := f.Read(sample[:])
		if isProbablyBinary(sample[:n]) {
			return nil
		}
		f.Seek(0, 0)

		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			if re.MatchString(scanner.Text()) {
				fmt.Fprintf(&sb, "%s:%d:%s\n", path, lineNo, scanner.Text())
				matches++
				if matches >= maxGrepMatches {
					break
				}
			}
		}
		return nil
	})
	if walkErr != nil && walkErr != filepath.SkipAll && ctx.Err() == nil {
		return ErrorResultf("search failed: %v", walkErr), nil
	}
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}

	if matches == 0 {
		return Result{Content: "no matches"}, nil
	}
	if matches >= maxGrepMatches {
		sb.WriteString(fmt.Sprintf("\n[stopped at %d matches; narrow the pattern, path, or glob]\n", maxGrepMatches))
	}
	return Result{Content: sb.String()}, nil
}
