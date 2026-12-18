package main

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	t.Chdir(t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(cwd, "proj")
	if err := os.Mkdir(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, cwd, "notes.txt", "x")

	ok := []struct {
		args []string
		want options
	}{
		{nil, options{workDir: cwd}},
		{[]string{"proj"}, options{workDir: proj}},
		{[]string{"-r"}, options{workDir: cwd, resume: true}},
		{[]string{"-resume"}, options{workDir: cwd, resume: true}},
		{[]string{"--resume"}, options{workDir: cwd, resume: true}},
		{[]string{"-r", "20261218"}, options{workDir: cwd, resume: true, id: "20261218"}},
		{[]string{"-r", "proj"}, options{workDir: proj, resume: true}},
		{[]string{"-r", "2026", "proj"}, options{workDir: proj, resume: true, id: "2026"}},
	}
	for _, tc := range ok {
		got, err := parseArgs(tc.args)
		if err != nil || got != tc.want {
			t.Errorf("parseArgs(%q) = %+v, %v; want %+v", tc.args, got, err, tc.want)
		}
	}

	failures := []struct {
		args      []string
		want      string
		withUsage bool
	}{
		{[]string{"proj", "other"}, "unexpected arguments", true},
		{[]string{"proj", "-r"}, "unexpected arguments", true},
		{[]string{"-r", "id", "proj", "extra"}, "unexpected arguments", true},
		{[]string{"-x"}, "flag provided but not defined: -x", true},
		{[]string{"-r", "id", "missing"}, "target directory", false},
		{[]string{"notes.txt"}, "is not a directory", false},
	}
	for _, tc := range failures {
		_, err := parseArgs(tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("parseArgs(%q) err = %v, want one containing %q", tc.args, err, tc.want)
			continue
		}
		if got := strings.Contains(err.Error(), "usage: merlot"); got != tc.withUsage {
			t.Errorf("parseArgs(%q): usage shown = %v, want %v", tc.args, got, tc.withUsage)
		}
	}

	if _, err := parseArgs([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("-h err = %v, want flag.ErrHelp", err)
	}
}
