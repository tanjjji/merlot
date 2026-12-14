package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/tui"
)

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

	workDir, err := targetDir()
	if err != nil {
		return err
	}

	dir, err := config.Dir()
	if err != nil {
		return err
	}
	catalogPath := config.CatalogPath(dir)
	catalog, err := config.LoadCatalog(catalogPath)
	if err != nil {
		return err
	}
	statePath := config.StatePath(dir)
	state, hasState, err := config.LoadState(statePath)
	if err != nil {
		return err
	}
	settings, settingsNotice, warnings, err := loadSettings(config.SettingsPath(settingsDir(dir)))
	if err != nil {
		return err
	}
	env, err := envTarget()
	if err != nil {
		return err
	}

	files, instructionsNotice, instructionWarnings := loadInstructions(workDir, settings.Instructions)
	found, skillsNotice, skillWarnings := loadSkills(workDir, settings.Skills)
	warnings = append(warnings, instructionWarnings...)
	warnings = append(warnings, skillWarnings...)

	tools := newTools(workDir, found)
	a := agent.New(nil, tools)
	a.Instructions = files
	a.Skills = found
	a.Setup = describeSetup(workDir, settings, files, found, tools)

	sw := &switcher{agent: a, catalog: catalog, env: env, catalogPath: catalogPath, statePath: statePath}
	notice, err := sw.start(state, hasState)
	if err != nil {
		return err
	}

	model := tui.NewModel(a, sw)
	for _, n := range []string{notice, settingsNotice, instructionsNotice, skillsNotice} {
		if n != "" {
			model.Notify(n)
		}
	}
	for _, w := range warnings {
		model.Warn(w)
	}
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
