package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func skipWithoutXDG(t *testing.T) {
	t.Helper()
	if !usesXDG() {
		t.Skip("no XDG base directories on " + runtime.GOOS)
	}
}

func noRepo(t *testing.T) func() (string, bool) {
	return func() (string, bool) {
		t.Error("checkout looked up outside the dev environment")
		return "", false
	}
}

func TestResolvePaths_FollowsXDGOutsideDev(t *testing.T) {
	skipWithoutXDG(t)
	configHome, stateHome := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("XDG_STATE_HOME", stateHome)

	want := Paths{
		Catalog:  filepath.Join(configHome, "merlot", "models.json"),
		Settings: filepath.Join(configHome, "merlot", "settings.json"),
		State:    filepath.Join(stateHome, "merlot", "state.json"),
		Sessions: filepath.Join(stateHome, "merlot", "sessions"),
	}
	for _, env := range []string{"", "prod", "development"} {
		got, err := resolvePaths(env, noRepo(t))
		if err != nil {
			t.Fatalf("%q: %v", env, err)
		}
		if got != want {
			t.Errorf("%q: got %+v, want %+v", env, got, want)
		}
	}
}

func TestResolvePaths_StateDefaultsToLocalState(t *testing.T) {
	skipWithoutXDG(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")

	for _, stateHome := range []string{"", "relative/state"} {
		t.Setenv("XDG_STATE_HOME", stateHome)
		got, err := resolvePaths("", noRepo(t))
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, ".config", "merlot", "models.json"); got.Catalog != want {
			t.Errorf("XDG_STATE_HOME=%q: catalog = %q, want %q", stateHome, got.Catalog, want)
		}
		if want := filepath.Join(home, ".local", "state", "merlot", "state.json"); got.State != want {
			t.Errorf("XDG_STATE_HOME=%q: state = %q, want %q", stateHome, got.State, want)
		}
		if want := filepath.Join(home, ".local", "state", "merlot", "sessions"); got.Sessions != want {
			t.Errorf("XDG_STATE_HOME=%q: sessions = %q, want %q", stateHome, got.Sessions, want)
		}
	}
}

func TestResolvePaths_DevKeepsEverythingInTheCheckout(t *testing.T) {
	root := t.TempDir()
	got, err := resolvePaths("dev", func() (string, bool) { return root, true })
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".config")
	want := Paths{
		Catalog:  filepath.Join(dir, "models.json"),
		Settings: filepath.Join(dir, "settings.json"),
		State:    filepath.Join(dir, "state.json"),
		Sessions: filepath.Join(dir, "sessions"),
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestResolvePaths_DevWithoutCheckoutFails(t *testing.T) {
	_, err := resolvePaths("dev", func() (string, bool) { return "", false })
	if err == nil || !strings.Contains(err.Error(), "ENVIRONMENT=dev") {
		t.Errorf("err = %v, want one naming ENVIRONMENT=dev", err)
	}
}

func TestResolvePaths_DevFindsThisCheckout(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	if !filepath.IsAbs(file) {
		t.Skip("built with -trimpath")
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Dir(filepath.Dir(wd))
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		t.Skip("not running from a git checkout")
	}

	t.Setenv("ENVIRONMENT", "dev")
	got, err := ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, ".config", "settings.json"); got.Settings != want {
		t.Errorf("settings = %q, want %q", got.Settings, want)
	}
}
