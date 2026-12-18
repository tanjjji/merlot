package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	environmentVar = "ENVIRONMENT"
	devEnvironment = "dev"
	devDir         = ".config"
	appDir         = "merlot"
)

type Paths struct {
	Catalog  string
	Settings string
	State    string
	Sessions string
}

func ResolvePaths() (Paths, error) {
	return resolvePaths(os.Getenv(environmentVar), sourceRepo)
}

func resolvePaths(env string, repo func() (string, bool)) (Paths, error) {
	if env == devEnvironment {
		root, ok := repo()
		if !ok {
			return Paths{}, fmt.Errorf("config: %s=%s but merlot's git checkout could not be found: build merlot inside its checkout without -trimpath, or unset %s", environmentVar, devEnvironment, environmentVar)
		}
		dir := filepath.Join(root, devDir)
		return pathsIn(dir, dir), nil
	}

	configDir, err := userConfigDir()
	if err != nil {
		return Paths{}, err
	}
	stateDir, err := userStateDir()
	if err != nil {
		return Paths{}, err
	}
	return pathsIn(configDir, stateDir), nil
}

func pathsIn(configDir, stateDir string) Paths {
	return Paths{
		Catalog:  filepath.Join(configDir, "models.json"),
		Settings: filepath.Join(configDir, "settings.json"),
		State:    filepath.Join(stateDir, "state.json"),
		Sessions: filepath.Join(stateDir, "sessions"),
	}
}

func usesXDG() bool {
	switch runtime.GOOS {
	case "darwin", "ios", "windows", "plan9":
		return false
	}
	return true
}

func userConfigDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: locating user config dir: %w", err)
	}
	return filepath.Join(base, appDir), nil
}

func userStateDir() (string, error) {
	if !usesXDG() {
		return userConfigDir()
	}
	base := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("config: locating user state dir: %w", err)
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, appDir), nil
}
