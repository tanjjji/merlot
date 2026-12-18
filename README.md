# merlot

A minimal agentic coding harness in Go. It runs a model in a tool-use loop inside a terminal UI, with a `Bash` tool, plus a `Skill` tool when skills are found.

## Running

Requires Go 1.25+.

```sh
go build -o merlot ./cmd/merlot
./merlot [-r [id]] [path]
```

`path` is the directory the agent works in; it defaults to the current directory. `-r` (or `-resume`) picks up a saved conversation instead of starting a new one: see [Resuming a session](#resuming-a-session). Flags go before the path.

### Runtime files

merlot reads `models.json` and `settings.json`, which you edit, and writes `state.json` and the `sessions/` directory for itself. Where they live depends on the `ENVIRONMENT` variable, which can also come from the `.env` file:

| `ENVIRONMENT` | `models.json`, `settings.json` | `state.json`, `sessions/` |
|---|---|---|
| unset, or anything but `dev` | `$XDG_CONFIG_HOME/merlot` (default `~/.config/merlot`) | `$XDG_STATE_HOME/merlot` (default `~/.local/state/merlot`) |
| `dev` | `.config/` at the root of merlot's checkout | the same `.config/` |

On macOS and Windows, which have no XDG directories, all of them go in the platform's user config directory (`~/Library/Application Support/merlot`, `%AppData%\merlot`).

`dev` is for working on merlot itself: the files sit next to the code, in a directory git ignores. merlot finds its checkout from the source path compiled into the binary, so it must be built inside the checkout (`go build`, `go run` or `go install ./cmd/merlot`) and without `-trimpath`; if the checkout can't be found, merlot stops at startup with an error.

### Model configuration

Models are listed in `models.json`, grouped by provider. A provider is one connection: the API format, the base URL and the name of the environment variable holding its key. Keys are never stored in the file.

```json
{
  "providers": {
    "anthropic": {
      "api": "anthropic",
      "baseUrl": "https://api.anthropic.com",
      "apiKey": "ANTHROPIC_API_KEY",
      "models": [{ "id": "claude-opus-5-5" }, { "id": "claude-sonnet-5-5" }]
    },
    "ollama": {
      "api": "openai",
      "baseUrl": "http://localhost:11434/v1",
      "models": [{ "id": "qwen3-coder" }]
    }
  }
}
```

| Field | Required | Description |
|---|---|---|
| `api` | yes | API format: `anthropic` (Messages API), `openai` (any OpenAI-compatible Chat Completions endpoint) or `google` (Gemini API `generateContent`) |
| `baseUrl` | yes | Endpoint base URL |
| `apiKey` | no | Name of the environment variable holding the key. It is sent as `x-api-key` (anthropic), `Authorization: Bearer` (openai) or `x-goog-api-key` (google) |
| `models[].id` | yes | Model ID sent to the endpoint |

Provider names must not contain `/` or spaces, and `env` is reserved. Key variables can also come from a `.env` file in the directory you run `merlot` from; real environment variables take precedence over it.

`/model` opens a picker with every `model — provider` pair; `/model provider/model` switches directly. The choice is saved to `state.json` and restored on the next start. Switching between providers with the same `api` keeps the conversation; switching to a different `api` starts a new one. Entries whose key variable is unset are marked and can't be selected until it is set.

At startup the model is picked in this order: the `MODEL_*` variables below, then the saved choice, then the first model in `models.json`.

| Variable | Description |
|---|---|
| `MODEL_PROVIDER` | API format, as `api` above |
| `MODEL_BASE_URL` | Endpoint base URL |
| `MODEL_NAME` | Model ID |
| `MODEL_API_KEY` | The key itself |

When set, they appear in `/model` as provider `env` and are never saved.

Each format expects the base URL differently:

```sh
# anthropic: base URL without /v1; requests go to {base}/v1/messages
api=anthropic  baseUrl=https://api.anthropic.com

# openai: base URL including /v1; requests go to {base}/chat/completions
api=openai     baseUrl=http://localhost:11434/v1

# google: base URL including the API version; requests go to {base}/models/{model}:generateContent
api=google     baseUrl=https://generativelanguage.googleapis.com/v1beta
```

With `google`, the adapter sends each thought signature back on the part it came with, which Gemini 3 and later require during function calling.

### Settings

`settings.json`, next to `models.json`, switches project instructions and skills on or off and says where to find them. merlot creates it with the defaults below on its first start (if it can't, it warns and uses the defaults). It applies to every project and is edited by hand; it is read once at startup, so restart merlot after changing it.

```json
{
  "instructions": {
    "enabled": true,
    "files": ["AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "CLAUDE.local.md", "GEMINI.md"]
  },
  "skills": {
    "enabled": true,
    "project": { "enabled": true, "dirs": [".claude/skills", ".agents/skills"] },
    "global": { "enabled": true, "dirs": ["~/.claude/skills", "~/.agents/skills"] }
  },
  "sessions": { "enabled": true }
}
```

| Field | Default | Description |
|---|---|---|
| `instructions.enabled` | `true` | `false` skips project instructions entirely: no file is read |
| `instructions.files` | as above | Paths relative to the project root, read in this order; absolute paths and `..` are rejected |
| `skills.enabled` | `true` | `false` skips skills entirely: no directory is read and the `Skill` tool is not offered |
| `skills.project.enabled` | `true` | Project skills: the ones in the repository merlot works in |
| `skills.project.dirs` | as above | Paths relative to the project root, searched in this order; absolute paths, `~` and `..` are rejected |
| `skills.global.enabled` | `true` | Global skills: the ones installed on the machine, shared by every project |
| `skills.global.dirs` | as above | Absolute paths or paths starting with `~/`, searched in this order |
| `sessions.enabled` | `true` | `false` stops conversations from being saved to `sessions/` |

A key left out keeps its default, so a file with just `{"skills": {"global": {"enabled": false}}}` also works, and a file written before a section existed still gets that section's defaults. Unknown keys and invalid entries stop merlot at startup with an error.

### Project instructions

At startup merlot reads the instruction files listed in `instructions.files` from the root of the directory it works in (the `path` argument, not merlot's own repository) and adds them to the system prompt, each wrapped in `<instructions path="…">`. Only the root is read: files in subdirectories are ignored.

Missing and empty files are skipped silently. A file that is a symlink to, or an exact copy of, one already read is included once. Each file is capped at 32,000 bytes, and a truncated file ends with a note saying so. A file that can't be read (no permission, a directory with that name) is skipped with a warning when merlot starts; the files that were loaded are listed in the same place.

### Skills

A skill is a directory holding a `SKILL.md` whose frontmatter has a `name` and a `description`, followed by the instructions themselves:

```markdown
---
name: pdf
description: Extract text and tables from PDF files. Use when the user works with PDFs.
---

# PDF

Run scripts/extract.py …
```

merlot looks for `<dir>/<name>/SKILL.md` in each directory of the enabled levels, project first and then global, one level deep, following symlinks and skipping hidden directories. Only the name and description go into the system prompt; when a task matches, the model calls the `Skill` tool, which returns the full `SKILL.md` body together with the skill's directory, so files the skill mentions can be reached with `Bash`. The body is read when the tool runs, so edits to it apply without a restart; the list of skills is fixed at startup. Like any tool call, it waits for your approval.

- `name` must be up to 64 lowercase letters, digits and hyphens, and `description` up to 1,024 characters. Other frontmatter keys are ignored.
- A project skill overrides a global skill with the same name; the override is listed when merlot starts. Two skills with the same name in the same level are a mistake: the first one found wins and the other is skipped with a warning. A `SKILL.md` reached through two directories, as with a symlink, is read once.
- A skill with `disable-model-invocation: true` is meant to be started by you, not the model. merlot can't start skills by hand yet, so these are left out and listed as user-only when merlot starts.
- A `SKILL.md` that can't be read or has invalid frontmatter is skipped with a warning when merlot starts; the skills that were loaded are listed in the same place, grouped by level.

### Sessions

Each conversation is saved while it happens, so a crash loses at most the line being written. The file is `sessions/<project>/<id>.jsonl` in the state directory (see [Runtime files](#runtime-files)): `<project>` is the working directory with `/` replaced by `-`, and `<id>` is the start time plus a random suffix, such as `20261218-093015-a1b2c3`, so the files sort by date. The directory is created with mode `700` and each file with mode `600`, since tool output can hold secrets. Nothing is written until the first message, so opening and closing merlot leaves no file behind. The header shows the current session's id, or `session: new` until that first message.

Each line is one JSON object, appended and never rewritten:

```jsonl
{"type":"session","version":1,"id":"20261218-093015-a1b2c3","created_at":"…","work_dir":"/home/you/project","provider":"anthropic","model":"claude-opus-5-5","api":"anthropic"}
{"type":"message","at":"…","message":{"role":"user","content":[{"type":"text","text":"list the files"}]}}
{"type":"message","at":"…","message":{"role":"assistant","content":[{"type":"tool_call","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]},"usage":{"input_tokens":1200,"output_tokens":80}}
{"type":"message","at":"…","message":{"role":"user","content":[{"type":"tool_result","tool_call_id":"toolu_1","name":"Bash","content":"…","is_error":false}]}}
{"type":"model","at":"…","provider":"anthropic","model":"claude-sonnet-5-5","api":"anthropic"}
```

- `session` opens the file: the session id, when it started, the working directory and the model in use when the first message was sent.
- `message` is one message of the history, in the same shape as the messages in `/context save`. The model's replies carry the token usage the provider reported. A tool call whose input isn't valid JSON keeps it as a string in `input_raw`.
- `model` records a `/model` switch to another model with the same `api`. Switching to a different `api` starts a new conversation, and so a new file.

The system prompt is not saved. If a write fails, merlot warns once and stops saving that conversation instead of leaving a file with gaps; the conversation itself goes on.

#### Resuming a session

From the command line:

```sh
merlot -r                          # the session of this project with the most recent activity
merlot -r 20261218-0930            # the session whose id is, or starts with, 20261218-0930
merlot -r 20261218-0930 ../other   # the same, for another project
```

Only sessions recorded for the same working directory are considered. Without an id, merlot takes the one with the most recent activity, so a session resumed yesterday counts as newer than one started this morning; if the project has none yet, it starts a new session and says so. With an id, a full id or any prefix that matches a single session works; a prefix that matches several lists them, and one that matches none is an error. A single argument after `-r` is taken as the path when a directory with that name exists, and as the id otherwise.

The conversation comes back as it was: the TUI redraws it, the token counts in the header, the status line and `/context` continue from where they stopped, and new messages are appended to the same file. The system prompt is built again from the current instruction files, skills and tools.

- The session must have been recorded with the same `api` as the model merlot starts with, since signatures and tool call ids don't carry over between APIs. Otherwise merlot stops with an error naming both; pick a model of the session's `api` with `/model` (the choice is saved for the next start) and resume again. Another model or provider with the same `api` is fine, and the switch is recorded in the file.
- If merlot stopped while a tool call was running, that call is closed with an error result (`merlot exited before this tool call finished`), which is also written to the file, and a warning says so.
- A last line cut short by a crash is dropped with a warning, and removed from the file when the session continues. Any other damaged line, or a file written by a newer merlot, stops startup with an error naming the file and line.
- Resuming needs `sessions.enabled`; with it off, `-r`, `/resume` and `/new` are errors.

Inside merlot, `/resume` does the same without restarting. It lists the project's sessions, most recent activity first, each with that time, its model, how many messages it holds and its first prompt; the current one is marked with `●`. `↑`/`↓` and `Enter` resume one and `Esc` cancels. `/resume <id>` skips the list and takes a full id or a unique prefix, like `-r`. The screen is cleared and redrawn with the resumed conversation; the conversation you leave stays in its own file, and choosing the current session changes nothing. The same `api` rule applies: on a mismatch merlot shows the error and keeps the current conversation. A file that can't be read is left out of the list.

`/new` starts a new session: the screen, the history and the token totals in the status line start over, and the previous session stays saved.

### Controls

- `Enter` sends a message.
- `/model` switches the model (`↑`/`↓`, `Enter`, `Esc` in the picker).
- `/resume [id]` resumes a saved session of this project and `/new` starts a new one (see [Resuming a session](#resuming-a-session)).
- `/context` opens a scrollable view of everything the next request will send: the loaded instruction files and skills, the system prompt, the tool definitions and every message block in full, with a size and token breakdown per section. `Esc` or `q` closes it.
- `/context save [file]` writes the same context as JSON (mode `600`). Without a file it writes `merlot-context-<timestamp>.json` in the directory you ran `merlot` from.
- `y` / `n` approves or denies a pending tool call.
- `Ctrl+C` cancels the current turn; press it again when idle to quit.

## Flow

1. **Startup** (`cmd/merlot`): parse the flags, load `.env`, resolve where the runtime files live, read `models.json` and `state.json`, read `settings.json` (creating it with the defaults if missing), build the provider for the chosen model, resolve the working directory, load the project instruction files and skills when they are enabled, register the `Bash` tool (and `Skill` when skills were found), prepare the session file when sessions are on, restore the session asked for with `-r` and start the TUI.
2. **Turn** (`internal/agent`): your message is appended to the history (and to the session file, when sessions are on) and sent to the model together with the system prompt (including the project instructions and the list of skills) and the tool definitions.
3. **Tool calls**: if the model asks for tools, each call is shown in the TUI and waits for your approval. An approved `Bash` call runs via `sh -c` in the working directory, with a 2-minute default timeout and output capped at 30 KB; an approved `Skill` call returns that skill's instructions, also capped at 30 KB. A denied or failed call goes back to the model as an error result.
4. **Loop**: the model's reply and the tool results are appended to the history and the session file, and the model is called again. The turn ends when the model replies without tool calls, or after 30 model round-trips.
5. **Usage**: each response's token usage is normalized by its adapter (input includes cached prompt tokens, output includes reasoning tokens) and summed for the session, shown in the status line as `in / out`. `/context` uses the last request's usage as the real token count and estimates only what was added after it; when the provider reports no usage, every count is estimated from text size.

Providers (`internal/provider`) translate between the harness's provider-agnostic message types (`internal/message`) and each API's wire format, so the loop never deals with a specific API.

## Layout

```
cmd/merlot/                  entrypoint, provider construction and model switching
internal/agent/              agent loop
internal/config/             runtime file locations, models.json catalog, saved state and settings.json
internal/instructions/       project instruction files (AGENTS.md, CLAUDE.md, ...)
internal/message/            provider-agnostic conversation types
internal/provider/           Provider interface
  anthropic/                 Messages API adapter
  openaicompat/              Chat Completions adapter
  google/                    Gemini generateContent adapter
  providertest/              shared contract scenarios for adapters
internal/session/            session files (JSONL)
internal/skills/             skill discovery and SKILL.md frontmatter
internal/tool/               Tool interface, registry, Bash and Skill
internal/tui/                Bubble Tea interface
```

## Tests

```sh
go test ./...
```
