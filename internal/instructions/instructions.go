package instructions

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

const MaxFileBytes = 32_000

type File struct {
	Path      string
	Content   string
	Truncated bool
}

func Load(root string, names []string) ([]File, []string) {
	var (
		files    []File
		warnings []string
		opened   []os.FileInfo
	)
	for _, name := range names {
		name = filepath.Clean(name)
		path := filepath.Join(root, name)

		info, err := os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			warnings = append(warnings, skipped(name, err))
			continue
		}
		if !info.Mode().IsRegular() {
			warnings = append(warnings, fmt.Sprintf("skipped %s: not a regular file", name))
			continue
		}
		if slices.ContainsFunc(opened, func(o os.FileInfo) bool { return os.SameFile(o, info) }) {
			continue
		}
		opened = append(opened, info)

		content, truncated, err := read(path)
		if err != nil {
			warnings = append(warnings, skipped(name, err))
			continue
		}
		if content == "" || slices.ContainsFunc(files, func(f File) bool { return f.Content == content }) {
			continue
		}
		files = append(files, File{Path: filepath.ToSlash(name), Content: content, Truncated: truncated})
	}
	return files, warnings
}

func read(path string) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return "", false, err
	}
	truncated := len(data) > MaxFileBytes
	if truncated {
		n := MaxFileBytes
		for n > 0 && !utf8.RuneStart(data[n]) {
			n--
		}
		data = data[:n]
	}

	content := strings.TrimSpace(strings.ToValidUTF8(string(data), "�"))
	if truncated && content != "" {
		content += fmt.Sprintf("\n\n[truncated at %d bytes; read the file for the rest]", MaxFileBytes)
	}
	return content, truncated, nil
}

func skipped(name string, err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Sprintf("skipped %s: %v", name, err)
}
