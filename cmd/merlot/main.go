package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/tui"
)

func run() error {
	opts, err := parseArgs(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Print(usage)
		return nil
	}
	if err != nil {
		return err
	}
	workDir := opts.workDir

	if err := godotenv.Load(".env"); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("loading .env: %w", err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		return err
	}
	catalog, err := config.LoadCatalog(paths.Catalog)
	if err != nil {
		return err
	}
	state, hasState, err := config.LoadState(paths.State)
	if err != nil {
		return err
	}
	settings, settingsNotice, warnings, err := loadSettings(paths.Settings)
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
	a.Policy = newPolicy(settings.Permissions)
	a.Setup = describeSetup(workDir, settings, files, found, tools)

	sessions, sessionsNotice := startSessions(paths.Sessions, workDir, settings.Sessions)
	if sessions != nil {
		a.Recorder = sessions
		defer sessions.Close()
	}

	sw := &switcher{agent: a, catalog: catalog, env: env, catalogPath: paths.Catalog, statePath: paths.State, sessions: sessions}
	notice, err := sw.start(state, hasState)
	if err != nil {
		return err
	}

	var resume resumed
	if opts.resume {
		resume, err = resumeSession(sw, sessions, paths.Sessions, workDir, opts.id)
		if err != nil {
			return err
		}
	}

	model := tui.NewModel(a, sw)
	if sessions != nil {
		model.SetSessions(&sessionManager{sw: sw, writer: sessions, root: paths.Sessions, workDir: workDir})
	}
	for _, n := range []string{notice, settingsNotice, instructionsNotice, skillsNotice, sessionsNotice} {
		if n != "" {
			model.Notify(n)
		}
	}
	for _, w := range warnings {
		model.Warn(w)
	}
	if resume.restored {
		model.ShowHistory()
	}
	if resume.notice != "" {
		model.Notify(resume.notice)
	}
	for _, w := range resume.warnings {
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

func newPolicy(p config.PermissionSettings) *agent.Policy {
	rules := make([]agent.Rule, len(p.AlwaysAsk))
	for i, r := range p.AlwaysAsk {
		rules[i] = agent.Rule{Tool: r.Tool, Commands: r.Commands}
	}
	return agent.NewPolicy(rules)
}
