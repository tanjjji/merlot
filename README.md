# merlot

A minimal agentic coding harness in Go. It runs a model in a tool-use loop inside a terminal UI, with a single tool: `Bash`.

## Running

Requires Go 1.25+.

```sh
go build -o merlot ./cmd/merlot
./merlot [path]
```

`path` is the directory the agent works in; it defaults to the current directory.

### Model configuration

The model is configured through environment variables, or a `.env` file in the directory you run `merlot` from (see `.env.example`). Real environment variables take precedence over `.env`. Nothing has a default value.

| Variable | Required | Description |
|---|---|---|
| `MODEL_PROVIDER` | yes | API format: `anthropic` (Messages API), `openai` (any OpenAI-compatible Chat Completions endpoint) or `google` (Gemini API `generateContent`) |
| `MODEL_BASE_URL` | yes | Endpoint base URL |
| `MODEL_NAME` | yes | Model ID sent to the endpoint |
| `MODEL_API_KEY` | no | Sent as `x-api-key` (anthropic), `Authorization: Bearer` (openai) or `x-goog-api-key` (google) when set |

Each format expects the base URL differently:

```sh
# anthropic: base URL without /v1; requests go to {base}/v1/messages
MODEL_PROVIDER=anthropic
MODEL_BASE_URL=https://api.anthropic.com

# openai: base URL including /v1; requests go to {base}/chat/completions
MODEL_PROVIDER=openai
MODEL_BASE_URL=http://localhost:11434/v1

# google: base URL including the API version; requests go to {base}/models/{MODEL_NAME}:generateContent
MODEL_PROVIDER=google
MODEL_BASE_URL=https://generativelanguage.googleapis.com/v1beta
```

With `google`, the adapter sends each thought signature back on the part it came with, which Gemini 3 and later require during function calling.

### Controls

- `Enter` sends a message.
- `y` / `n` approves or denies a pending tool call.
- `Ctrl+C` cancels the current turn; press it again when idle to quit.

## Flow

1. **Startup** (`cmd/merlot`): load `.env`, build the provider from the `MODEL_*` variables, resolve the working directory, register the `Bash` tool and start the TUI.
2. **Turn** (`internal/agent`): your message is appended to the history and sent to the model together with the system prompt and the tool definitions.
3. **Tool calls**: if the model asks for tools, each call is shown in the TUI and waits for your approval. An approved call runs via `sh -c` in the working directory, with a 2-minute default timeout and output capped at 30 KB. A denied or failed call goes back to the model as an error result.
4. **Loop**: the tool results are appended to the history and the model is called again. The turn ends when the model replies without tool calls, or after 30 model round-trips.

Providers (`internal/provider`) translate between the harness's provider-agnostic message types (`internal/message`) and each API's wire format, so the loop never deals with a specific API.

## Layout

```
cmd/merlot/                  entrypoint and configuration
internal/agent/              agent loop
internal/message/            provider-agnostic conversation types
internal/provider/           Provider interface
  anthropic/                 Messages API adapter
  openaicompat/              Chat Completions adapter
  google/                    Gemini generateContent adapter
  providertest/              shared contract scenarios for adapters
internal/tool/               Tool interface, registry and Bash
internal/tui/                Bubble Tea interface
```

## Tests

```sh
go test ./...
```
