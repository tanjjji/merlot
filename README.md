# merlot

A model-agnostic CLI harness for agentic code editing, written in Go. This
document describes the architecture as actually implemented: a working
agentic loop — model call → tool execution → permission gate → model call —
driven by a Bubble Tea TUI, with two interchangeable provider backends.

Explicitly out of scope for this codebase (see "Non-goals" at the end):
sandboxing, context compaction, session persistence, hooks/plugins/MCP,
config-driven permission rules, and token streaming.

## Layout

```
.env.example                     documents every env var; copy to .env and fill in
.env                              your local secrets (gitignored, never committed)
cmd/merlot/main.go                entrypoint: loads .env, wires provider + tools + gate + agent, starts the TUI
internal/
  message/                       canonical, provider-agnostic conversation types
  provider/                      Provider interface + request/response types
    anthropic/                   Anthropic Messages API adapter
    openaicompat/                OpenAI-compatible chat/completions adapter (Ollama, vLLM, ...)
    providertest/                shared scenario table used to contract-test both adapters
  tool/                          the Tool interface, the 6 built-in tools, and the Registry
  permission/                    the deny/allow/ask gate
  agent/                         the agentic loop itself
  tui/                           Bubble Tea model/update/view
```

Dependencies: `charmbracelet/bubbletea`, `bubbles`, `lipgloss` for the TUI,
`bmatcuk/doublestar/v4` for glob matching. Everything else (HTTP calls,
process execution, file I/O) is standard library — no SDK dependency on
either model provider.

## The core idea: one canonical message format, N providers

Every layer above `provider/anthropic` and `provider/openaicompat` only ever
sees `internal/message.Message`. Neither Anthropic's `tool_use`/`tool_result`
blocks nor OpenAI's `tool_calls`/`role:"tool"` messages leak past the adapter
boundary.

```go
type ContentBlock interface{ isContentBlock() }

type TextBlock struct{ Text string }
type ToolCallBlock struct {
    ID    string          // provider-assigned, echoed back in the matching result
    Name  string
    Input json.RawMessage
}
type ToolResultBlock struct {
    ToolCallID string
    Content    string
    IsError    bool
}

type Message struct {
    Role    Role // "user" | "assistant"
    Content []ContentBlock
}
```

A `Message` mixes block types freely (e.g. an assistant turn can carry text
*and* a tool call), but in practice the agent loop only ever constructs two
shapes: a plain user/assistant turn, or a `user`-role message that's purely a
bundle of `ToolResultBlock`s (the reply to a batch of tool calls). Both
adapters rely on that invariant when translating to their own wire format —
see `openaicompat/adapter.go`'s `toWireMessages`, which explodes a
tool-result bundle into one `role:"tool"` message per result.

### `Provider` interface

```go
type Provider interface {
    Name() string
    Capabilities() Capabilities
    Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
}
```

`Complete` is **non-streaming by design** for this phase — see "Non-goals."
`CompleteRequest` carries `System`, the full `[]message.Message` history, and
`[]ToolDefinition` (name/description/JSON Schema, translated by each adapter
into its own tool-declaration format). `CompleteResponse` carries the
model's `message.Message` plus a `StopReason` (`end_turn` / `tool_use` /
`max_tokens`) — this is what tells the agent loop whether to keep going.

### Two adapters, one contract

- **`provider/anthropic`** — talks to `POST /v1/messages` directly over
  `net/http` (no Anthropic SDK). `system` is a top-level field;
  `tool_use`/`tool_result` content blocks map 1:1 to `ToolCallBlock`/
  `ToolResultBlock`.
- **`provider/openaicompat`** — talks to `POST {baseURL}/chat/completions`,
  the wire format shared by Ollama, vLLM, LM Studio, etc. `system` becomes
  the first message in the list; tool calls round-trip through
  `tool_calls`/`function.arguments` (a JSON string, not a raw object, per
  the OpenAI wire format) and results become `role:"tool"` messages keyed by
  `tool_call_id`.

Both adapters are exercised by `provider/providertest`, a **shared scenario
table** (plain text reply, single tool call, max-tokens truncation) that
each adapter's test wires up against an `httptest.Server` returning that
scenario in its own wire format, then asserts the *same* canonical
`CompleteResponse` shape comes out. This is what proves the abstraction
doesn't leak — a bug that only shows up in one adapter's translation logic
gets caught here, not by accident in the agent loop.

Live-network validation status: the Anthropic adapter follows the
documented Messages API shape but hasn't been run against a live key in
this environment. The OpenAI-compatible adapter has **not** been validated
against a real Ollama instance (none was available in the dev environment)
— only against the wire-format fixtures above. If you point it at Ollama,
use a model known to support tool calling (`qwen2.5-coder`, `llama3.1`) and
verify tool-call round-tripping before trusting it.

## Tools

```go
type Tool interface {
    Name() string
    Description() string
    InputSchema() json.RawMessage
    Execute(ctx context.Context, input json.RawMessage) (Result, error)
}
```

A `Registry` maps name → `Tool` and produces `[]provider.ToolDefinition` for
the model. `Execute` returns a `Result{Content, IsError}` for *expected*
failures (bad path, ambiguous match, non-zero exit) — the `error` return is
reserved for something that shouldn't have happened. This distinction
matters because the agent loop always needs to hand the model *something*
back for a tool call, even a failed one, so it can react instead of
retrying blind.

| Tool | Input | Notes |
|---|---|---|
| `Read` | `path, offset?, limit?` | cat -n-style output; relative paths resolve against the session's working directory |
| `Write` | `path, content` | creates parent dirs; overwrite gating lives in the agent, not here (see below) |
| `Edit` | `path, old_string, new_string, replace_all?` | exact string match only, no regex; errors on 0 or (ambiguous ∧ !replace_all) matches |
| `Bash` | `command, timeout_ms?` | `sh -c`, 2-minute default timeout, output truncated at 30,000 bytes with a note appended |
| `Grep` | `pattern, path?, glob?` | pure Go: `regexp` (RE2) + `filepath.WalkDir`, optional `doublestar` glob filter, binary files skipped via a null-byte sniff, capped at 200 matches |
| `Glob` | `pattern, path?` | `doublestar.FilepathGlob`, sorted by mtime descending, capped at 100 results |

**Design note — why `Grep` is pure Go, not `rg`:** the spec allowed either;
this machine has no `ripgrep` binary installed, so shelling out to `rg`
would have made the tool silently unusable. Pure Go costs some speed on
huge trees but has no external dependency.

**Design note — the read-before-write rule lives in the agent, not the
tool.** `Write` and `Edit` will happily overwrite a file that was never
read. The guard that stops that (a file that already exists must have been
`Read` in this session before `Write`/`Edit` can touch it) is implemented in
`agent.Agent.checkReadBeforeWrite`, tracked via `Agent.ReadFiles`, a set of
resolved absolute paths. The tools themselves have no concept of "this
session" — that's session state, and belongs where the session lives. Both
sides resolve relative paths identically via the shared
`tool.ResolvePath(workDir, path)` helper, so the set membership check can't
drift from what the tool actually touched.

## Permissions

```go
type Decision int
const ( Allow Decision = iota; Ask; Deny )

type Gate interface {
    Check(toolName string, input json.RawMessage) (Decision, string, error)
}
```

`Check` never blocks — it's a pure function of (tool, input) to a decision
plus a human-readable description for when that decision is `Ask`. Whether
and how to actually prompt a human is entirely the caller's problem; the
gate doesn't know a UI exists.

`RuleGate` evaluates an ordered `[]Rule{ToolName, Pattern, Decision}` list.
Matching is by exact tool name plus an optional `Pattern`: for `Bash` it's a
command-string prefix, for every other tool it's a `doublestar` glob against
the input's `path` field. An empty `Pattern` matches every call to that
tool. **Deny always wins**, regardless of rule order or how generic a
matching `Allow` rule is — the evaluator scans every matching rule and
short-circuits the instant it finds a `Deny`, rather than returning early on
the first `Allow` it sees. No rule matching returns `Ask` by default (fail
safe, not fail open).

The MVP ships one hardcoded policy (`permission.DefaultRules`), with no
`Deny` rules configured — but the rule engine supports them today, so adding
a deny-list later (e.g. `Edit` on `**/secrets.env`) is pure configuration,
not a rework:

```go
var DefaultRules = []Rule{
    {ToolName: "Read", Decision: Allow},
    {ToolName: "Grep", Decision: Allow},
    {ToolName: "Glob", Decision: Allow},
    {ToolName: "Write", Decision: Ask},
    {ToolName: "Edit", Decision: Ask},
    {ToolName: "Bash", Decision: Ask},
}
```

`Bash` is treated as a monolithic Ask in the MVP — no automatic allow for
"safe" prefixes like `git status`. Command-prefix allow-rules are supported
by the engine (see `matchesPattern`'s `Bash` case) but none ship by default:
pattern-matching shell commands into "safe" and "unsafe" is easy to get
wrong in the safe direction, and getting it wrong there is a real hole, not
a UX papercut.

## The agent loop

`agent.Agent.RunTurn` is the whole engine:

```
append user message to History
loop up to MaxIterations (default 30):
    resp = Provider.Complete(History, Tools)
    append resp.Message to History
    if resp.StopReason != tool_use:
        return  // final answer is already in History
    for each ToolCallBlock in resp.Message:
        result = executeToolCall(call)   // gate → maybe ask → execute
    append a user-role message bundling all ToolResultBlocks to History
return error: hit MaxIterations without finishing
```

Points worth calling out because they're easy to get subtly wrong in a
hand-rolled agent loop:

- **The iteration ceiling is unconditional and present from the first
  commit**, not bolted on later — an unbounded tool-call loop is the most
  common failure mode in a homemade harness, and there's no code path that
  bypasses the ceiling.
- **`ctx` is threaded through every blocking call** (`Provider.Complete`,
  every `Tool.Execute`), so a cancelled context — e.g. the user hitting
  Ctrl+C mid-turn in the TUI — actually stops work in flight rather than
  just stopping the loop from starting a new iteration.
- **Every tool call gets a `ToolResultBlock` back, even on failure** —
  unknown tool name, denied permission, gate error, execution error, and
  the read-before-write violation all produce an error-flagged result fed
  back to the model, never a silently dropped call. That's what lets the
  model notice a call failed and try something else instead of repeating
  the same broken call forever.
- **Tool calls within one turn execute sequentially**, not in parallel.
  Simpler error handling, and — more importantly — it means only one
  permission prompt is ever pending at a time, which the TUI's design
  depends on (see below).
- `executeToolCall` funnels every exit path through a single `finish`
  closure so the `OnToolResult` observability hook (see next section) fires
  exactly once per call, regardless of which of the five ways the call can
  end.

`PermissionAsker` is the seam between the loop and whatever UI is driving
it:

```go
type PermissionAsker func(toolName, description string) bool
```

The loop calls it synchronously and blocks on its return value when the
gate says `Ask`. It has no idea the caller is a terminal — it could just as
well be a script that always returns `true`, which is exactly what the
agent's own unit tests do.

### Observability hooks

```go
OnToolCall   func(name string, input json.RawMessage)
OnToolResult func(name string, result tool.Result)
```

Optional fields on `Agent`, called around every tool execution —
including auto-allowed ones like `Read` that never hit `PermissionAsker`.
Without these, the TUI would only ever find out about `Write`/`Edit`/`Bash`
calls (the ones that ask), and would render nothing for the read-only tools
the model uses to look around. They must not block; a slow implementation
stalls the loop, since they're called synchronously inline.

## The TUI

`internal/tui` is a Bubble Tea `Model` with three collaborating message
sources: user keystrokes (`tea.KeyMsg`), terminal resizes
(`tea.WindowSizeMsg`), and progress messages pushed in from the agent's
background goroutine (`permissionRequestMsg`, `toolCallStartedMsg`,
`toolCallFinishedMsg`, `turnDoneMsg`).

**Why a goroutine at all, given `Complete` is non-streaming:** a blocking
`Complete` call would freeze Bubble Tea's single event loop for the entire
duration of a model response if run inline. Every `tea.Cmd` already runs in
its own goroutine by construction, so `RunTurn` (including everything it
blocks on: the HTTP call, `Bash` exec, and — crucially — a pending
permission prompt) executes there, off the UI thread. Progress is
streamed back into `Update` via `tea.Program.Send`, which is the
program's threadsafe ingestion point for exactly this pattern.

```
Enter pressed (Update goroutine)
  → creates ctx/cancel, stores cancel in m.cancelTurn, wires OnToolCall/OnToolResult
  → dispatches runTurnCmd(ctx, cancel, input) as a tea.Cmd
        │
        ▼ (new goroutine, spawned by Bubble Tea)
  RunTurn executes; on each tool call:
      OnToolCall/OnToolResult  →  program.Send(toolCall*Msg)   ─┐
      Ask-gated call           →  program.Send(permissionRequestMsg{respond: chan}) │
                                   blocks on <-respond or <-ctx.Done()               │
                                                                                     ▼
                                                            Update goroutine processes
                                                            the message, re-renders,
                                                            and — for a permission
                                                            request — waits for y/n
                                                            before sending into `respond`
  RunTurn returns → program.Send(turnDoneMsg{err})
```

**A concurrency rule this code takes seriously:** every field on `Model`
that Bubble Tea's `Update` reads is written *only* from `Update`'s own
goroutine — never from inside a `tea.Cmd` closure. `m.cancelTurn` and the
agent's `OnToolCall`/`OnToolResult` closures are assigned synchronously in
`handleKey` (the Update goroutine) *before* the `tea.Cmd` is dispatched, not
from inside the `Cmd`'s own goroutine — the goroutine-spawn boundary is what
gives that assignment a happens-before guarantee for the new goroutine.
Everything the background goroutine reports back crosses through
`program.Send`, whose internal channel establishes the same guarantee in
the other direction. The whole test suite passes under `go test -race`;
this is the invariant that makes that true, and it's the one to preserve if
you touch `update.go`.

While a permission prompt is pending (`m.pendingAsk != nil`) or a turn is
processing, the text input is inert — `y`/`n`/`Esc` are the only keys that
do anything, resolving the pending request and unblocking the loop's
`select` on `<-respond` (or `<-ctx.Done()` if Ctrl+C cancelled the turn out
from under a pending prompt). Since tool calls in a turn run sequentially
(see above), there is only ever at most one `pendingAsk` at a time — the UI
never has to reconcile two simultaneous prompts.

## `cmd/merlot/main.go`

Wires it all together: loads configuration and resolves which provider to
use (see "Configuration" below), builds it, resolves the directory to
operate on, registers all six tools rooted there, builds the default
`RuleGate`, and starts the Bubble Tea program with `tea.WithAltScreen()`.

### Configuration

Nothing about provider selection or credentials needs to be decided before
`merlot` starts — `HARNESS_PROVIDER`/`ANTHROPIC_API_KEY` set in the real
environment are honored if present (so scripted/CI use is unaffected), but
if they're not, `merlot` figures it out interactively at runtime instead of
just erroring:

**1. `loadEnv`** checks two files, in order, via `godotenv` — neither ever
overrides a variable already set in the real shell environment, and a
missing file at either location is not an error:

- **`.env` in the current working directory** — for per-project overrides,
  e.g. developing merlot itself, or pinning one project to a different
  model. Only applies when you invoke `merlot` from that directory.
- **`~/.config/merlot/.env`** — checked regardless of where `merlot` is
  invoked from or which directory it's told to edit. This is what makes
  "install once, run `merlot .` from any project" actually work: without
  it, an installed `merlot` run from inside some other project would find
  no local `.env` and fail with "ANTHROPIC_API_KEY is not set," since a
  key living only in `merlot`'s own repo directory is invisible from
  anywhere else.

**2. `ensureProviderChoice`** — if `HARNESS_PROVIDER` still isn't set after
step 1 and stdin is a real terminal, prompts once ("Anthropic" or
"Ollama / a local OpenAI-compatible endpoint"; a blank answer defaults to
Anthropic) and saves the answer to `~/.config/merlot/.env` via
`saveGlobalConfigValue`, so every later run already has it and is never
asked again. The prompt-parsing logic itself (`promptProviderChoice`) takes
a plain `io.Reader` rather than reading `os.Stdin` directly, specifically
so it's unit-testable (`cmd/merlot/main_test.go`) without a real terminal.
Non-interactively (no TTY), this step is skipped and `buildProvider`'s own
default (Anthropic) applies, matching prior behavior for scripted/CI use.

**3. `resolveMissingConfig`** — if `buildProvider` then still fails (the
Anthropic path needs `ANTHROPIC_API_KEY`; the Ollama path has no required
key, so this never triggers for it) and stdin is a real terminal, prompts
for the key with `term.ReadPassword` (never echoed to the screen or left in
shell history), saves it the same way, sets it in the process environment,
and retries `buildProvider` — the TUI launches immediately in the same run,
no restart needed. Non-interactively, this falls back to creating the
template file (if missing) and naming its exact path in the error, since
there's nothing to interactively ask in that case.

## Building, running, and testing

For developing merlot itself from within this repo:

```sh
cp .env.example .env   # then fill in ANTHROPIC_API_KEY (or switch to ollama)
```

Using the installed binary from other projects doesn't need this step —
see "Install locally" below, which bootstraps `~/.config/merlot/.env` for
you on first run.

### Run without installing

For quick iteration while developing — compiles and runs in one step, no
binary left behind:

```sh
go run ./cmd/merlot                  # operate on the current directory
go run ./cmd/merlot /path/to/project # operate on another directory instead
```

### Build a binary

```sh
go build -o merlot ./cmd/merlot
./merlot /path/to/project
```

### Install locally (`merlot` from anywhere)

`go install` puts the binary wherever `GOBIN` points, or `$GOPATH/bin` if
`GOBIN` is unset — check with `go env GOBIN GOPATH`. That directory needs to
be on your `PATH` for the plain `merlot` command to resolve; if it isn't,
either add it to `PATH` once, or point `GOBIN` at a directory that's
already there (e.g. `~/.local/bin` on most Linux setups):

```sh
GOBIN=$HOME/.local/bin go install ./cmd/merlot
```

After that, `merlot ./path/to/project` works from any directory, in any
shell session, no `go run`/`./merlot` needed. The first time it runs
without a key configured anywhere, it'll just prompt for one (hidden input)
and save it — see "Configuration" above.

**Reinstalling after code changes**: `go install` always rebuilds from
current source, so re-running the exact same command overwrites the old
binary in place — there's no separate "update" step:

```sh
GOBIN=$HOME/.local/bin go install ./cmd/merlot
```

Do this after every change you want to test through the installed `merlot`
command rather than via `go run`. `which merlot` confirms which binary a
plain `merlot` invocation resolves to, in case more than one is on `PATH`.

### Test

```sh
go build ./... && go vet ./... && go test -race ./...
```

What's actually covered, layer by layer:

- **Tools** (`internal/tool/*_test.go`): table-driven, one file per tool,
  real filesystem via `t.TempDir()`.
- **Permissions** (`internal/permission/gate_test.go`): default-rules
  coverage, unknown-tool fallback, and the deny-beats-generic-allow
  ordering guarantee.
- **Providers** (`providertest` + one test file per adapter): the shared
  contract table described above.
- **Agent loop** (`internal/agent/loop_test.go`): a scripted
  `fakeProvider` replays exact response sequences to drive the loop through
  text-only replies, tool calls, Ask-then-approve, Ask-then-deny (and
  confirms the turn continues, not aborts), the read-before-write gate for
  both existing and brand-new files, the iteration ceiling, an unknown tool
  name, and context cancellation.
- **Full-stack integration** (`internal/agent/integration_test.go`): the
  one test that isn't mocked at the `Provider` interface — it runs the real
  `anthropic.Adapter` against an `httptest.Server` replying in genuine
  Anthropic wire format, with the real tool registry and real `RuleGate`,
  to prove the layers actually compose end to end and not just in
  isolation.
- **TUI** (`internal/tui/update_test.go`): calls `Update` directly with
  synthetic messages (no real terminal) to check permission prompts block
  input correctly and resolve to the right channel value, and that tool
  call/result messages append the expected log entries.

## Non-goals (by design, not oversight)

These were explicitly deferred so this codebase could get a correct,
working loop rather than partial coverage of a longer feature list:

- **Sandboxing** — `Bash` runs directly on the host; the permission gate is
  the only thing standing between the model and your shell.
- **Streaming** — `Provider.Complete` returns once, at the end of
  generation. The TUI stays responsive during that wait via the goroutine
  pattern above, which is a *different* problem than token streaming and
  solved independently of it.
- **Context compaction** — `Agent.History` grows unbounded for the life of
  the process; nothing prunes or summarizes it.
- **Session persistence** — history lives in memory only; closing the
  process loses it.
- **Hooks / skills / plugins / subagents / MCP** — none of these concepts
  exist in this codebase.
- **Config-driven permission rules** — `permission.DefaultRules` is a Go
  literal, not read from a file. The `Rule`/`RuleGate` shape was built to
  make that an additive change later, not a redesign.
- **Parallel tool-call execution** — see "The agent loop" above.
