// Command merlot is a minimal, model-agnostic agentic coding CLI: it wires
// a provider (Anthropic or any OpenAI-compatible endpoint), the six
// built-in tools, a permission gate, and the agent loop into a Bubble Tea
// TUI.
//
// Usage:
//
//	merlot [path]
//
// With no argument it operates on the current working directory. With a
// path argument, it operates on that directory instead — .env is still
// loaded from the current working directory (wherever you invoke merlot
// from), independent of which directory it's told to edit.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
	"github.com/tanjjji/merlot/internal/tool"
	"github.com/tanjjji/merlot/internal/tui"
)

func buildProvider() (provider.Provider, error) {
	switch os.Getenv("HARNESS_PROVIDER") {
	case "openai-compat", "ollama":
		baseURL := os.Getenv("HARNESS_BASE_URL")
		if baseURL == "" {
			baseURL = "http://localhost:11434/v1"
		}
		model := os.Getenv("HARNESS_MODEL")
		if model == "" {
			model = "qwen2.5-coder"
		}
		return &openaicompat.Adapter{BaseURL: baseURL, APIKey: os.Getenv("HARNESS_API_KEY"), Model: model}, nil
	default:
		apiKey := os.Getenv("ANTHROPIC_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("ANTHROPIC_API_KEY is not set (set HARNESS_PROVIDER=ollama to use a local model instead)")
		}
		model := os.Getenv("HARNESS_MODEL")
		if model == "" {
			model = "claude-sonnet-4-5"
		}
		return anthropic.New(apiKey, model), nil
	}
}

func buildTools(workDir string) *tool.Registry {
	registry := tool.NewRegistry()
	registry.Register(&tool.ReadTool{WorkDir: workDir})
	registry.Register(&tool.WriteTool{WorkDir: workDir})
	registry.Register(&tool.EditTool{WorkDir: workDir})
	registry.Register(&tool.BashTool{WorkDir: workDir})
	registry.Register(&tool.GrepTool{WorkDir: workDir})
	registry.Register(&tool.GlobTool{WorkDir: workDir})
	return registry
}

// loadEnv loads variables from a .env file in the current working
// directory, if one exists. It never overrides variables already set in
// the real environment, and a missing file is not an error — .env is
// optional. This is independent of the target directory merlot is asked
// to edit: your API key lives with the invocation, not the project.
func loadEnv() error {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("loading .env: %w", err)
	}
	return nil
}

// targetDir resolves the directory merlot should operate on: the first CLI
// argument if given, otherwise the current working directory.
func targetDir() (string, error) {
	if len(os.Args) > 1 {
		abs, err := filepath.Abs(os.Args[1])
		if err != nil {
			return "", fmt.Errorf("resolving path %q: %w", os.Args[1], err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("target directory %q: %w", abs, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("target %q is not a directory", abs)
		}
		return abs, nil
	}
	return os.Getwd()
}

func run() error {
	if err := loadEnv(); err != nil {
		return err
	}

	p, err := buildProvider()
	if err != nil {
		return err
	}

	workDir, err := targetDir()
	if err != nil {
		return err
	}

	a := agent.New(p, buildTools(workDir), permission.NewRuleGate(permission.DefaultRules))
	a.WorkDir = workDir

	model := tui.NewModel(a)
	prog := tea.NewProgram(model, tea.WithAltScreen())
	model.SetProgram(prog)

	_, err = prog.Run()
	return err
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "merlot:", err)
		os.Exit(1)
	}
}
