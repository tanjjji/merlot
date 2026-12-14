package skills

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	FileName             = "SKILL.md"
	MaxNameLength        = 64
	MaxDescriptionLength = 1024
	maxHeaderBytes       = 64 << 10
)

type Skill struct {
	Name        string
	Description string
	Scope       string
	Path        string
	Dir         string
}

type Source struct {
	Scope string
	Dirs  []string
}

type Result struct {
	Skills     []Skill
	UserOnly   []string
	Overridden []string
	Warnings   []string
}

type claimed struct {
	scope   string
	display string
}

type loader struct {
	root    string
	visited []os.FileInfo
	names   map[string]claimed
	Result
}

func Load(root string, sources []Source) Result {
	l := loader{root: root, names: make(map[string]claimed)}
	for _, src := range sources {
		l.load(src)
	}
	return l.Result
}

func (l *loader) load(src Source) {
	r := &l.Result
	for _, configured := range src.Dirs {
		dir, err := resolve(l.root, configured)
		if err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %v", configured, err))
			continue
		}
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %v", configured, reason(err)))
			continue
		}

		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			skillDir := filepath.Join(dir, e.Name())
			if info, err := os.Stat(skillDir); err != nil || !info.IsDir() {
				continue
			}
			path := filepath.Join(skillDir, FileName)
			display := filepath.ToSlash(filepath.Join(configured, e.Name(), FileName))

			info, err := os.Stat(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %v", display, reason(err)))
				continue
			}
			if !info.Mode().IsRegular() {
				r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: not a regular file", display))
				continue
			}
			if slices.ContainsFunc(l.visited, func(v os.FileInfo) bool { return os.SameFile(v, info) }) {
				continue
			}
			l.visited = append(l.visited, info)

			meta, err := readHeader(path)
			if err != nil {
				r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %v", display, reason(err)))
				continue
			}
			name, description := meta["name"], strings.Join(strings.Fields(meta["description"]), " ")
			if err := validate(name, description); err != nil {
				r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %v", display, err))
				continue
			}

			if prev, ok := l.names[name]; ok {
				switch {
				case prev.scope == src.Scope:
					r.Warnings = append(r.Warnings, fmt.Sprintf("skipped %s: %s already uses the name %q", display, prev.display, name))
				case !slices.Contains(r.Overridden, name):
					r.Overridden = append(r.Overridden, name)
				}
				continue
			}
			l.names[name] = claimed{scope: src.Scope, display: display}

			if strings.EqualFold(meta["disable-model-invocation"], "true") {
				r.UserOnly = append(r.UserOnly, name)
				continue
			}
			r.Skills = append(r.Skills, Skill{Name: name, Description: description, Scope: src.Scope, Path: path, Dir: skillDir})
		}
	}
}

func (s Skill) Body() (string, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return "", err
	}
	_, body, err := split(string(data))
	return body, err
}

func resolve(root, dir string) (string, error) {
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, strings.TrimPrefix(dir, "~")), nil
	}
	if filepath.IsAbs(dir) {
		return dir, nil
	}
	return filepath.Join(root, dir), nil
}

func readHeader(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxHeaderBytes))
	if err != nil {
		return nil, err
	}
	header, _, err := split(string(data))
	if err != nil {
		return nil, err
	}
	return frontmatter(header)
}

func validate(name, description string) error {
	switch {
	case name == "":
		return errors.New("frontmatter has no name")
	case len(name) > MaxNameLength || strings.ContainsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	}):
		return fmt.Errorf("name %q must be up to %d lowercase letters, digits and hyphens", name, MaxNameLength)
	case description == "":
		return errors.New("frontmatter has no description")
	case utf8.RuneCountInString(description) > MaxDescriptionLength:
		return fmt.Errorf("description is longer than %d characters", MaxDescriptionLength)
	}
	return nil
}

func reason(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}
