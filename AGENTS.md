# AGENTS.md

## Scope boundaries

Each layer owns its concern; none reaches into another's.

- **UI** (`internal/tui`): rendering, input, scrolling, permission prompts. Talks to the harness only through `agent.Agent` hooks (`OnAssistantText`, `OnToolCall`, `OnToolResult`, `OnUsage`), the `PermissionAsker` and the read-only `Agent.Snapshot()`. Never edits history and knows nothing about providers.
- **Harness** (`internal/agent`, `internal/tool`, `internal/message`, `internal/config`, `internal/instructions`, `internal/skills`, `cmd/merlot`): the loop, history, system prompt, tool execution, limits and config. Works only with the types in `internal/message` and `internal/provider`. No rendering and no wire formats.
- **Providers** (`internal/provider/<name>`): translate those types to and from one API's wire format: HTTP, auth, stop reasons and the API's quirks. Nothing provider-specific leaks upward; if the shared types must grow, the new field stays generic (e.g. `Signature`). Every adapter passes `providertest`.

## Rules

1. Never commit or open a PR. Finish with a suggested commit message in Karma style (`type(scope): subject` + body).
2. Write no code comments unless asked.
3. Add no new dependency without first stating why it's needed and what it gains over the standard library or current deps.
4. Every file merlot reads or writes at runtime (`models.json`, `settings.json`, `state.json`, sessions and any future one) is located by one shared resolver; never build such a path anywhere else.
   - `ENVIRONMENT=dev`: all of them live in `.config/` at the root of merlot's own checkout, which is gitignored. If the checkout can't be found, startup fails instead of falling back.
   - Any other value, or unset: they live outside the repository, following the XDG base directories. Configuration the user edits (`models.json`, `settings.json`) goes in `$XDG_CONFIG_HOME/merlot` (default `~/.config/merlot`); state merlot writes for itself (`state.json`, sessions) goes in `$XDG_STATE_HOME/merlot` (default `~/.local/state/merlot`).
