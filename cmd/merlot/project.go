package main

import (
	"fmt"
	"strings"

	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/instructions"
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

func loadSkills(workDir string, s config.SkillSettings) (found []skills.Skill, notice string, warnings []string) {
	if !s.Enabled {
		return nil, "skills: off (settings.json)", nil
	}

	scopes := []struct {
		name  string
		scope config.SkillScope
	}{
		{"project", s.Project},
		{"global", s.Global},
	}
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

func newTools(workDir string, found []skills.Skill) *tool.Registry {
	tools := tool.NewRegistry()
	tools.Register(&tool.BashTool{WorkDir: workDir})
	if len(found) > 0 {
		tools.Register(tool.NewSkillTool(found))
	}
	return tools
}
