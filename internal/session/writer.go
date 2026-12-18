package session

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tanjjji/merlot/internal/message"
	"github.com/tanjjji/merlot/internal/provider"
)

const Version = 1

const (
	lineSession = "session"
	lineMessage = "message"
	lineModel   = "model"
)

type Model struct {
	Provider string `json:"provider"`
	Name     string `json:"model"`
	API      string `json:"api"`
}

type usageJSON struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type headerLine struct {
	Type      string    `json:"type"`
	Version   int       `json:"version"`
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	WorkDir   string    `json:"work_dir"`
	Model
}

type messageLine struct {
	Type    string          `json:"type"`
	At      time.Time       `json:"at"`
	Message message.Message `json:"message"`
	Usage   *usageJSON      `json:"usage,omitempty"`
}

type modelLine struct {
	Type string    `json:"type"`
	At   time.Time `json:"at"`
	Model
}

type Writer struct {
	mu      sync.Mutex
	dir     string
	workDir string
	id      string
	model   Model
	file    *os.File
	err     error
}

func NewWriter(root, workDir string) *Writer {
	return &Writer{
		dir:     filepath.Join(root, projectKey(workDir)),
		workDir: workDir,
		id:      newID(time.Now()),
	}
}

func projectKey(workDir string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':':
			return '-'
		}
		return r
	}, workDir)
}

func newID(t time.Time) string {
	suffix := make([]byte, 3)
	rand.Read(suffix)
	return t.Format("20060102-150405") + "-" + hex.EncodeToString(suffix)
}

func (w *Writer) Dir() string {
	return w.dir
}

func (w *Writer) ID() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.id
}

func (w *Writer) Saved() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.file != nil
}

func (w *Writer) SetModel(m Model) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if m == w.model {
		return
	}
	w.model = m
	if w.file != nil && w.err == nil {
		w.write(modelLine{Type: lineModel, At: time.Now(), Model: m})
	}
}

func (w *Writer) Record(m message.Message, usage *provider.Usage) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err == nil && w.file == nil {
		w.open()
	}
	if w.err != nil {
		return w.err
	}

	line := messageLine{Type: lineMessage, At: time.Now(), Message: m}
	if usage != nil {
		line.Usage = &usageJSON{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}
	}
	w.write(line)
	return w.err
}

func (w *Writer) Rotate() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		w.file.Close()
		w.file = nil
	}
	w.id = newID(time.Now())
	w.err = nil
}

func (w *Writer) Continue(t Transcript) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		w.file.Close()
		w.file = nil
	}
	if t.partialTail {
		if err := os.Truncate(t.Path, t.size); err != nil {
			return fmt.Errorf("session: %w", err)
		}
	}
	f, err := os.OpenFile(t.Path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	w.file = f
	w.id = t.ID
	w.model = t.Model
	w.err = nil
	return nil
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

func (w *Writer) open() {
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		w.fail(err)
		return
	}
	path := filepath.Join(w.dir, w.id+fileExt)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		w.fail(err)
		return
	}
	w.file = f
	w.write(headerLine{
		Type:      lineSession,
		Version:   Version,
		ID:        w.id,
		CreatedAt: time.Now(),
		WorkDir:   w.workDir,
		Model:     w.model,
	})
}

func (w *Writer) write(line any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(line); err != nil {
		w.fail(err)
		return
	}
	if _, err := w.file.Write(buf.Bytes()); err != nil {
		w.fail(err)
	}
}

func (w *Writer) fail(err error) {
	w.err = fmt.Errorf("session: %w", err)
}
