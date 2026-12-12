package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/google"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
	"github.com/tanjjji/merlot/internal/tool"
	"github.com/tanjjji/merlot/internal/tui"
)

func buildProvider() (provider.Provider, error) {
	kind := os.Getenv("MODEL_PROVIDER")
	baseURL := os.Getenv("MODEL_BASE_URL")
	apiKey := os.Getenv("MODEL_API_KEY")
	model := os.Getenv("MODEL_NAME")

	if baseURL == "" {
		return nil, fmt.Errorf("MODEL_BASE_URL is not set")
	}
	if model == "" {
		return nil, fmt.Errorf("MODEL_NAME is not set")
	}

	switch kind {
	case "anthropic":
		return &anthropic.Adapter{BaseURL: baseURL, APIKey: apiKey, Model: model}, nil
	case "openai":
		return &openaicompat.Adapter{BaseURL: baseURL, APIKey: apiKey, Model: model}, nil
	case "google":
		return &google.Adapter{BaseURL: baseURL, APIKey: apiKey, Model: model}, nil
	default:
		return nil, fmt.Errorf("MODEL_PROVIDER must be \"anthropic\", \"openai\" or \"google\", got %q", kind)
	}
}

func targetDir() (string, error) {
	if len(os.Args) < 2 {
		return os.Getwd()
	}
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

func run() error {
	if err := godotenv.Load(".env"); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("loading .env: %w", err)
	}

	p, err := buildProvider()
	if err != nil {
		return err
	}

	workDir, err := targetDir()
	if err != nil {
		return err
	}

	tools := tool.NewRegistry()
	tools.Register(&tool.BashTool{WorkDir: workDir})

	model := tui.NewModel(agent.New(p, tools))
	prog := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())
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
