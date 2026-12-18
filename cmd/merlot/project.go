package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/instructions"
	"github.com/tanjjji/merlot/internal/session"
	"github.com/tanjjji/merlot/internal/skills"
	"github.com/tanjjji/merlot/internal/tool"
)

func loadSettings(path string) (config.Settings, string, []string, error) {
	s, found, err := config.LoadSettings(path)
	if err != nil || found {
		return s, "", nil, err
	}
	if err := config.SaveSettings(path, s); err != nil {
		return s, "", []string{fmt.Sprintf("settings: could not create %s, using the defaults: %v", path, err)}, nil
	}
	return s, "created " + path + " with the default settings", nil, nil
}

func loadInstructions(workDir string, s config.InstructionSettings) (files []instructions.File, notice string, warnings []string) {
	if !s.Enabled {
		return nil, "project instructions: off (settings.json)", nil
	}

	files, skipped := instructions.Load(workDir, s.Files)
	for _, w := range skipped {
		warnings = append(warnings, "project instructions: "+w)
	}
	if len(files) == 0 {
		return nil, "", warnings
	}

	names := make([]string, 0, len(files))
	for _, f := range files {
		name := f.Path
		if f.Truncated {
			name += " (truncated)"
		}
		names = append(names, name)
	}
	return files, "project instructions: " + strings.Join(names, ", "), warnings
}

type namedScope struct {
	name  string
	scope config.SkillScope
}

func skillScopes(s config.SkillSettings) []namedScope {
	return []namedScope{{"project", s.Project}, {"global", s.Global}}
}

func loadSkills(workDir string, s config.SkillSettings) (found []skills.Skill, notice string, warnings []string) {
	if !s.Enabled {
		return nil, "skills: off (settings.json)", nil
	}

	scopes := skillScopes(s)
	var sources []skills.Source
	var off []string
	for _, sc := range scopes {
		if sc.scope.Enabled {
			sources = append(sources, skills.Source{Scope: sc.name, Dirs: sc.scope.Dirs})
		} else {
			off = append(off, sc.name+" off (settings.json)")
		}
	}

	r := skills.Load(workDir, sources)
	for _, w := range r.Warnings {
		warnings = append(warnings, "skills: "+w)
	}

	var parts []string
	for _, sc := range scopes {
		var names []string
		for _, sk := range r.Skills {
			if sk.Scope == sc.name {
				names = append(names, sk.Name)
			}
		}
		if len(names) > 0 {
			parts = append(parts, strings.Join(names, ", ")+" ("+sc.name+")")
		}
	}
	if len(r.Overridden) > 0 {
		parts = append(parts, "global overridden by project: "+strings.Join(r.Overridden, ", "))
	}
	if len(r.UserOnly) > 0 {
		parts = append(parts, "user-only, skipped: "+strings.Join(r.UserOnly, ", "))
	}
	parts = append(parts, off...)
	if len(parts) > 0 {
		notice = "skills: " + strings.Join(parts, " · ")
	}
	return r.Skills, notice, warnings
}

func startSessions(dir, workDir string, s config.SessionSettings) (*session.Writer, string) {
	if !s.Enabled {
		return nil, "sessions: off (settings.json)"
	}
	w := session.NewWriter(dir, workDir)
	return w, "sessions: saved in " + w.Dir()
}

func newTools(workDir string, found []skills.Skill) *tool.Registry {
	tools := tool.NewRegistry()
	tools.Register(&tool.BashTool{WorkDir: workDir})
	if len(found) > 0 {
		tools.Register(tool.NewSkillTool(found))
	}
	return tools
}

func describeSetup(workDir string, s config.Settings, files []instructions.File, found []skills.Skill, tools *tool.Registry) agent.Setup {
	var setup agent.Setup

	candidates := slices.Clone(s.Instructions.Files)
	for _, name := range config.DefaultSettings().Instructions.Files {
		if !slices.Contains(candidates, name) {
			candidates = append(candidates, name)
		}
	}
	present, _ := instructions.Load(workDir, candidates)
	for _, f := range present {
		loaded := slices.ContainsFunc(files, func(l instructions.File) bool { return l.Path == f.Path })
		setup.Instructions = append(setup.Instructions, agent.Check{Name: f.Path, Loaded: loaded, Off: !loaded})
	}

	skillsOff := false
	for _, sc := range skillScopes(s.Skills) {
		off := !s.Skills.Enabled || !sc.scope.Enabled
		available := found
		if off {
			available = skills.Load(workDir, []skills.Source{{Scope: sc.name, Dirs: sc.scope.Dirs}}).Skills
		}
		var names []string
		for _, sk := range available {
			if sk.Scope == sc.name {
				names = append(names, sk.Name)
			}
		}
		if len(names) == 0 {
			continue
		}
		skillsOff = skillsOff || off
		setup.Skills = append(setup.Skills, agent.Check{Name: sc.name, Loaded: !off, Off: off, Items: names})
	}

	bash, skill := (&tool.BashTool{}).Name(), (&tool.SkillTool{}).Name()
	if _, ok := tools.Get(bash); ok {
		setup.Tools = append(setup.Tools, agent.Check{Name: bash, Loaded: true})
	}
	if _, ok := tools.Get(skill); ok {
		setup.Tools = append(setup.Tools, agent.Check{Name: skill, Loaded: true})
	} else if skillsOff {
		setup.Tools = append(setup.Tools, agent.Check{Name: skill, Off: true})
	}
	return setup
}
