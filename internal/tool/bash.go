package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

const (
	defaultBashTimeout = 2 * time.Minute
	maxBashOutputBytes = 30_000
)

type BashTool struct {
	WorkDir string
}

type bashInput struct {
	Command   string `json:"command"`
	TimeoutMs int    `json:"timeout_ms,omitempty"`
}

func (t *BashTool) Name() string        { return "Bash" }
func (t *BashTool) Description() string { return "Run a shell command and return its combined output." }

func (t *BashTool) InputSchema() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {"type": "string", "description": "Shell command to execute."},
			"timeout_ms": {"type": "integer", "description": "Timeout in milliseconds. Defaults to 120000."}
		},
		"required": ["command"]
	}`)
}

func (t *BashTool) Subjects(rawInput json.RawMessage) []string {
	var in bashInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return nil
	}
	return shellCommands(in.Command)
}

func (t *BashTool) Execute(ctx context.Context, rawInput json.RawMessage) (Result, error) {
	var in bashInput
	if err := json.Unmarshal(rawInput, &in); err != nil {
		return ErrorResultf("invalid input: %v", err), nil
	}
	if in.Command == "" {
		return ErrorResultf("command is required"), nil
	}

	timeout := defaultBashTimeout
	if in.TimeoutMs > 0 {
		timeout = time.Duration(in.TimeoutMs) * time.Millisecond
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "sh", "-c", in.Command)
	cmd.Dir = t.WorkDir

	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	runErr := cmd.Run()

	output := out.String()
	truncated := false
	if len(output) > maxBashOutputBytes {
		output = output[:maxBashOutputBytes]
		truncated = true
	}

	if truncated {
		output += fmt.Sprintf("\n\n[output truncated at %d bytes; refine the command to produce less output, e.g. pipe through head/grep]", maxBashOutputBytes)
	}

	if runCtx.Err() != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return Result{Content: output + fmt.Sprintf("\n\n[command timed out after %s]", timeout), IsError: true}, nil
	}

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return Result{Content: fmt.Sprintf("%s\n\n[exit status %d]", output, exitErr.ExitCode()), IsError: true}, nil
		}
		return Result{Content: fmt.Sprintf("%s\n\n[error: %v]", output, runErr), IsError: true}, nil
	}

	return Result{Content: output}, nil
}
