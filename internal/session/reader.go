package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

const fileExt = ".jsonl"

type Info struct {
	ID       string
	Path     string
	WorkDir  string
	Modified time.Time
}

type Transcript struct {
	Info
	CreatedAt time.Time
	Model     Model
	Messages  []message.Message

	LastUsage         provider.Usage
	LastUsageMessages int
	SessionUsage      provider.Usage

	Warnings []string

	size        int64
	partialTail bool
}

func List(root, workDir string) ([]Info, error) {
	dir := filepath.Join(root, projectKey(workDir))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("session: %w", err)
	}

	var out []Info
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), fileExt) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		h, err := readHeader(path)
		if err != nil || h.WorkDir != workDir {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{ID: h.ID, Path: path, WorkDir: h.WorkDir, Modified: fi.ModTime()})
	}
	slices.SortFunc(out, func(a, b Info) int {
		if c := b.Modified.Compare(a.Modified); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return out, nil
}

func Latest(root, workDir string) (Info, bool, error) {
	all, err := List(root, workDir)
	if err != nil || len(all) == 0 {
		return Info{}, false, err
	}
	return all[0], true, nil
}

func Find(root, workDir, id string) (Info, error) {
	all, err := List(root, workDir)
	if err != nil {
		return Info{}, err
	}
	var matches []Info
	for _, s := range all {
		if s.ID == id {
			return s, nil
		}
		if strings.HasPrefix(s.ID, id) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		return Info{}, fmt.Errorf("session: no saved session %q for %s", id, workDir)
	case 1:
		return matches[0], nil
	}
	ids := make([]string, len(matches))
	for i, s := range matches {
		ids[i] = s.ID
	}
	return Info{}, fmt.Errorf("session: %q matches %d sessions: %s", id, len(matches), strings.Join(ids, ", "))
}

func readHeader(path string) (headerLine, error) {
	f, err := os.Open(path)
	if err != nil {
		return headerLine{}, err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil {
		return headerLine{}, err
	}
	var h headerLine
	if err := json.Unmarshal(line, &h); err != nil {
		return headerLine{}, err
	}
	if h.Type != lineSession {
		return headerLine{}, fmt.Errorf("first line is %q, not a session header", h.Type)
	}
	return h, nil
}

func Load(path string) (Transcript, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Transcript{}, fmt.Errorf("session: %w", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Transcript{}, fmt.Errorf("session: %w", err)
	}

	t := Transcript{Info: Info{Path: path, Modified: fi.ModTime()}}
	complete := bytes.LastIndexByte(data, '\n') + 1
	t.size = int64(complete)
	if complete < len(data) {
		t.partialTail = true
		t.Warnings = append(t.Warnings, fmt.Sprintf("session %s: dropped an unfinished last line (%d bytes), left by a write that was cut short", filepath.Base(path), len(data)-complete))
	}
	if complete == 0 {
		return Transcript{}, fmt.Errorf("session: %s has no session header", path)
	}

	lines := bytes.Split(data[:complete-1], []byte("\n"))
	for i, line := range lines {
		if err := t.apply(i, line); err != nil {
			return Transcript{}, fmt.Errorf("session: %s line %d: %w", path, i+1, err)
		}
	}
	return t, nil
}

func (t *Transcript) apply(i int, line []byte) error {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return err
	}
	if i == 0 && head.Type != lineSession {
		return fmt.Errorf("expected a session header, got %q", head.Type)
	}

	switch head.Type {
	case lineSession:
		if i != 0 {
			return errors.New("session header after the first line")
		}
		var h headerLine
		if err := json.Unmarshal(line, &h); err != nil {
			return err
		}
		if h.Version != Version {
			return fmt.Errorf("version %d is not supported (this merlot reads version %d)", h.Version, Version)
		}
		t.ID, t.WorkDir, t.CreatedAt, t.Model = h.ID, h.WorkDir, h.CreatedAt, h.Model
	case lineMessage:
		var l messageLine
		if err := json.Unmarshal(line, &l); err != nil {
			return err
		}
		if l.Message.Role == "" {
			return errors.New("message line without a message")
		}
		t.Messages = append(t.Messages, l.Message)
		if l.Usage != nil {
			u := provider.Usage{InputTokens: l.Usage.InputTokens, OutputTokens: l.Usage.OutputTokens}
			t.LastUsage = u
			t.LastUsageMessages = len(t.Messages)
			t.SessionUsage = t.SessionUsage.Add(u)
		}
	case lineModel:
		var l modelLine
		if err := json.Unmarshal(line, &l); err != nil {
			return err
		}
		t.Model = l.Model
	default:
		return fmt.Errorf("unknown line type %q", head.Type)
	}
	return nil
}
