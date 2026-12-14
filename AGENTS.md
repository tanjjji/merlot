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
