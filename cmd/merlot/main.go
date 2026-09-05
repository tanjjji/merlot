// Command merlot is a minimal, model-agnostic agentic coding CLI: it wires
// a provider (Anthropic or any OpenAI-compatible endpoint), the six
// built-in tools, a permission gate, and the agent loop into a Bubble Tea
// TUI.
//
// Usage:
//
//	merlot [path]
//
// With no argument it operates on the current working directory. With a
// path argument, it operates on that directory instead. Configuration
// (API keys, provider choice) is read from a .env file in the current
// working directory if one exists, and from ~/.config/merlot/.env
// otherwise — see loadEnv.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/joho/godotenv"
	"golang.org/x/term"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/permission"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
	"github.com/tanjjji/merlot/internal/tool"
	"github.com/tanjjji/merlot/internal/tui"
)

func buildProvider() (provider.Provider, error) {
	switch os.Getenv("HARNESS_PROVIDER") {
	case "openai-compat", "ollama":
		baseURL := os.Getenv("HARNESS_BASE_URL")
		if baseURL == "" {
			baseURL = "http://localhost:11434/v1"
		}
		model := os.Getenv("HARNESS_MODEL")
		if model == "" {
			model = "qwen2.5-coder"
		}
		return &openaicompat.Adapter{BaseURL: baseURL, APIKey: os.Getenv("HARNESS_API_KEY"), Model: model}, nil
	default:
		apiKey := os.Getenv("ANTHROPIC_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("ANTHROPIC_API_KEY is not set (set HARNESS_PROVIDER=ollama to use a local model instead)")
		}
		model := os.Getenv("HARNESS_MODEL")
		if model == "" {
			model = "claude-sonnet-4-5"
		}
		return anthropic.New(apiKey, model), nil
	}
}

func buildTools(workDir string) *tool.Registry {
	registry := tool.NewRegistry()
	registry.Register(&tool.ReadTool{WorkDir: workDir})
	registry.Register(&tool.WriteTool{WorkDir: workDir})
	registry.Register(&tool.EditTool{WorkDir: workDir})
	registry.Register(&tool.BashTool{WorkDir: workDir})
	registry.Register(&tool.GrepTool{WorkDir: workDir})
	registry.Register(&tool.GlobTool{WorkDir: workDir})
	return registry
}

// globalConfigPath returns ~/.config/merlot/.env (respecting $XDG_CONFIG_HOME
// via os.UserConfigDir), the config file checked regardless of where merlot
// is invoked from or which directory it's told to edit.
func globalConfigPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "merlot", ".env"), nil
}

// loadEnv loads configuration from, in order: a .env file in the current
// working directory, then globalConfigPath(). Neither ever overrides a
// variable already set in the real environment, and a missing file at
// either location is not an error — both are optional.
//
// The local .env is for per-project overrides (e.g. developing merlot
// itself, or pinning a project to a different model). The global config is
// what makes "install once, run `merlot .` from any project" work without
// needing a .env copied into every directory you point merlot at.
func loadEnv() error {
	if err := loadEnvFile(".env"); err != nil {
		return err
	}
	if path, err := globalConfigPath(); err == nil {
		if err := loadEnvFile(path); err != nil {
			return err
		}
	}
	return nil
}

func loadEnvFile(path string) error {
	if err := godotenv.Load(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("loading %s: %w", path, err)
	}
	return nil
}

const configTemplate = `# merlot global configuration — checked from any directory you run merlot in.
# See .env.example in the project repo for the full list of variables.
HARNESS_PROVIDER=anthropic
ANTHROPIC_API_KEY=
`

// resolveMissingConfig handles a "provider not configured" error from
// buildProvider. When stdin is a real terminal, it prompts for the missing
// value right there (hidden input, like a password prompt), saves it to
// the global config file, and retries buildProvider — so a first run needs
// no separate edit-a-file step at all. When it isn't (CI, a pipe, no TTY
// to prompt on), it falls back to bootstrapping a template file and naming
// it in the error, since there's nothing to interactively ask in that case.
//
// This is coupled to buildProvider's only failure mode today: a missing
// ANTHROPIC_API_KEY on the default (Anthropic) provider path. The
// ollama/openai-compat path never fails this way since it has no required
// key. If buildProvider grows another required-config failure, extend the
// prompt here to match.
func resolveMissingConfig(cause error) (provider.Provider, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, bootstrapConfigFile(cause)
	}

	fmt.Fprintln(os.Stderr, cause)
	key, err := promptHidden("Enter your Anthropic API key (input hidden): ")
	if err != nil {
		return nil, fmt.Errorf("reading API key: %w", err)
	}
	if key == "" {
		return nil, fmt.Errorf("no key entered")
	}

	path, err := saveGlobalConfigValue("ANTHROPIC_API_KEY", key)
	if err != nil {
		return nil, fmt.Errorf("saving API key: %w", err)
	}
	fmt.Fprintf(os.Stderr, "saved to %s\n", path)

	os.Setenv("ANTHROPIC_API_KEY", key)
	return buildProvider()
}

// promptHidden writes prompt to stderr and reads one line from stdin
// without echoing it to the terminal, returning the trimmed result.
func promptHidden(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	input, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(input)), nil
}

// bootstrapConfigFile is the non-interactive fallback: create the global
// config file from a starter template if it doesn't exist yet (so there's
// one concrete file to go edit, not a README's worth of shell commands to
// run first), or just name it if it already exists.
func bootstrapConfigFile(cause error) error {
	path, err := globalConfigPath()
	if err != nil {
		return cause // no resolvable config dir on this platform; nothing more to add
	}
	if _, statErr := os.Stat(path); statErr == nil {
		return fmt.Errorf("%w (also checked %s)", cause, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return cause
	}
	if err := os.WriteFile(path, []byte(configTemplate), 0o600); err != nil {
		return cause
	}
	return fmt.Errorf("%w\n\ncreated a config template at %s — edit it, add your key, and run merlot again", cause, path)
}

// saveGlobalConfigValue sets key=value in the global config file, creating
// it from the starter template first if it doesn't exist, or replacing an
// existing key=... line (appending one if the key isn't present yet)
// otherwise. Returns the path written to.
func saveGlobalConfigValue(key, value string) (string, error) {
	path, err := globalConfigPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}

	content, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", err
		}
		content = []byte(configTemplate)
	}

	lines := strings.Split(string(content), "\n")
	prefix := key + "="
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, prefix) {
			lines[i] = prefix + value
			found = true
			break
		}
	}
	if !found {
		lines = append(lines, prefix+value)
	}

	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// targetDir resolves the directory merlot should operate on: the first CLI
// argument if given, otherwise the current working directory.
func targetDir() (string, error) {
	if len(os.Args) > 1 {
		abs, err := filepath.Abs(os.Args[1])
		if err != nil {
			return "", fmt.Errorf("resolving path %q: %w", os.Args[1], err)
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
	return os.Getwd()
}

func run() error {
	if err := loadEnv(); err != nil {
		return err
	}

	p, err := buildProvider()
	if err != nil {
		p, err = resolveMissingConfig(err)
		if err != nil {
			return err
		}
	}

	workDir, err := targetDir()
	if err != nil {
		return err
	}

	a := agent.New(p, buildTools(workDir), permission.NewRuleGate(permission.DefaultRules))
	a.WorkDir = workDir

	model := tui.NewModel(a)
	prog := tea.NewProgram(model, tea.WithAltScreen())
	model.SetProgram(prog)

	_, err = prog.Run()
	return err
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "merlot:", err)
		os.Exit(1)
	}
}
