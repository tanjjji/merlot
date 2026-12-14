package main

import (
	"fmt"
	"strings"

	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/instructions"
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
