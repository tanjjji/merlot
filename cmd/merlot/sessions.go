package main

import (
	"strings"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/session"
	"github.com/tanjjji/merlot/internal/tui"
)

type sessionManager struct {
	sw      *switcher
	writer  *session.Writer
	root    string
	workDir string
}

func (s *sessionManager) Current() (string, bool) {
	return s.writer.ID(), s.writer.Saved()
}

func (s *sessionManager) Sessions() ([]tui.SessionEntry, error) {
	infos, err := session.List(s.root, s.workDir)
	if err != nil {
		return nil, err
	}
	current, saved := s.Current()
	var out []tui.SessionEntry
	for _, info := range infos {
		t, err := session.Load(info.Path)
		if err != nil {
			continue
		}
		out = append(out, tui.SessionEntry{
			ID:       t.ID,
			Modified: info.Modified,
			Provider: t.Model.Provider,
			Model:    t.Model.Name,
			Messages: len(t.Messages),
			Prompt:   firstPrompt(t.Messages),
			Current:  saved && t.ID == current,
		})
	}
	return out, nil
}

func firstPrompt(msgs []message.Message) string {
	for _, m := range msgs {
		if m.Role != message.RoleUser {
			continue
		}
		if text := strings.TrimSpace(m.Text()); text != "" {
			line, _, _ := strings.Cut(text, "\n")
			return line
		}
	}
	return ""
}

func (s *sessionManager) Resume(id string) (tui.ResumeResult, error) {
	info, err := session.Find(s.root, s.workDir, id)
	if err != nil {
		return tui.ResumeResult{}, err
	}
	if current, saved := s.Current(); saved && info.ID == current {
		return tui.ResumeResult{Notice: "already in session " + current}, nil
	}
	r, err := restoreSession(s.sw, s.writer, info)
	if err != nil {
		return tui.ResumeResult{}, err
	}
	return tui.ResumeResult{Notice: r.notice, Warnings: r.warnings, Restored: true}, nil
}

func (s *sessionManager) New() (string, error) {
	s.writer.Rotate()
	s.sw.agent.NewSession()
	return "started a new session", nil
}
