package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const usage = `usage: merlot [-r [id]] [path]

  path          directory the agent works in (default: the current directory)
  -r, -resume   resume the session of this project with the most recent activity,
                or the one whose id is or starts with id
`

type options struct {
	workDir string
	resume  bool
	id      string
}

func parseArgs(args []string) (options, error) {
	fs := flag.NewFlagSet("merlot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts options
	fs.BoolVar(&opts.resume, "resume", false, "")
	fs.BoolVar(&opts.resume, "r", false, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return options{}, err
		}
		return options{}, fmt.Errorf("%w\n%s", err, usage)
	}

	rest := fs.Args()
	var path string
	switch {
	case !opts.resume && len(rest) <= 1:
		if len(rest) == 1 {
			path = rest[0]
		}
	case opts.resume && len(rest) == 1:
		if isDir(rest[0]) {
			path = rest[0]
		} else {
			opts.id = rest[0]
		}
	case opts.resume && len(rest) == 2:
		opts.id, path = rest[0], rest[1]
	case opts.resume && len(rest) == 0:
	default:
		return options{}, fmt.Errorf("unexpected arguments %q\n%s", rest, usage)
	}

	workDir, err := resolveWorkDir(path)
	if err != nil {
		return options{}, err
	}
	opts.workDir = workDir
	return opts, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func resolveWorkDir(path string) (string, error) {
	if path == "" {
		return os.Getwd()
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving path %q: %w", path, err)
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
