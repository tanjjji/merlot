package main

import (
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
)

const sourceSettingsDir = ".merlot"

func settingsDir(configDir string) string {
	if repo, ok := sourceRepo(); ok {
		return filepath.Join(repo, sourceSettingsDir)
	}
	return configDir
}

func sourceRepo() (string, bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", false
	}
	return findSourceRepo(file, info.Main.Path)
}

func findSourceRepo(file, module string) (string, bool) {
	if module == "" || !filepath.IsAbs(file) {
		return "", false
	}
	dir := filepath.Dir(file)
	for {
		data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil {
			if modulePath(data) != module {
				return "", false
			}
			if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
				return "", false
			}
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func modulePath(gomod []byte) string {
	for _, line := range strings.Split(string(gomod), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], "\"`")
		}
	}
	return ""
}
