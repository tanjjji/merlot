# Fluxo de execução do merlot

Este documento descreve, em detalhe, exatamente o que o código faz — em que
ordem, quais funções chamam quais, e o que cada uma faz internamente. É uma
descrição do comportamento atual do código (não da arquitetura em abstrato,
que está no `README.md`). Todo `arquivo:linha` referencia o estado do
código no momento em que este documento foi escrito.

---

## 1. Visão geral das camadas envolvidas

```
cmd/merlot/main.go        ponto de entrada: config, escolha de provider, monta tudo, inicia a TUI
   └─ internal/agent       o loop agêntico (RunTurn / executeToolCall)
       ├─ internal/provider        interface Provider + tipos canônicos de request/response
       │   ├─ internal/provider/anthropic     adapter HTTP pra Anthropic Messages API
       │   └─ internal/provider/openaicompat  adapter HTTP pra qualquer endpoint OpenAI-compatible
       ├─ internal/tool             as 6 tools (Read/Write/Edit/Bash/Grep/Glob) + Registry
       ├─ internal/permission       o gate deny/allow/ask
       └─ internal/message          tipos canônicos de mensagem (Message, ContentBlock, ...)
   └─ internal/tui          Bubble Tea: renderiza tudo, envia teclas, dispara turnos
```

Nenhuma camada abaixo de `agent` conhece a TUI. A TUI não conhece o
provider. O `agent` é o único ponto que fala com todo mundo.

---

## 2. Startup — da linha de comando até a TUI abrir na tela

Ponto de entrada: `func main()` em `cmd/merlot/main.go:339`. Ela só faz uma
coisa:

```go
func main() {
    if err := run(); err != nil {
        fmt.Fprintln(os.Stderr, "merlot:", err)
        os.Exit(1)
    }
}
```

Toda a lógica real está em `run()` (`main.go:306`), que executa esta
sequência **estritamente em ordem, sem paralelismo**:

```go
func run() error {
    if err := loadEnv(); err != nil { return err }              // passo 2.1
    if err := ensureProviderChoice(); err != nil { return err } // passo 2.2
    p, err := buildProvider()                                    // passo 2.3
    if err != nil {
        p, err = resolveMissingConfig(err)                       // passo 2.4 (só se 2.3 falhar)
        if err != nil { return err }
    }
    workDir, err := targetDir()                                  // passo 2.5
    if err != nil { return err }
    a := agent.New(p, buildTools(workDir), permission.NewRuleGate(permission.DefaultRules)) // passo 2.6
    a.WorkDir = workDir
    model := tui.NewModel(a)                                     // passo 2.7
    prog := tea.NewProgram(model, tea.WithAltScreen())           // passo 2.8
    model.SetProgram(prog)
    _, err = prog.Run()                                          // passo 2.9 — bloqueia até o usuário sair
    return err
}
```

### 2.1 `loadEnv()` — `main.go:94`

```go
func loadEnv() error {
    if err := loadEnvFile(".env"); err != nil { return err }
    if path, err := globalConfigPath(); err == nil {
        if err := loadEnvFile(path); err != nil { return err }
    }
    return nil
}
```

Chama `loadEnvFile(".env")` primeiro (relativo ao diretório onde o `merlot`
foi **invocado**, não ao diretório-alvo), depois `loadEnvFile(caminho)` onde
`caminho = globalConfigPath()` (`main.go:77`, que é
`os.UserConfigDir() + "/merlot/.env"`, tipicamente
`~/.config/merlot/.env`).

`loadEnvFile(path)` (`main.go:106`) chama `godotenv.Load(path)`. Essa
biblioteca:
- Lê o arquivo linha por linha, faz parse de `CHAVE=valor`.
- Para cada chave, só chama `os.Setenv` se a variável **ainda não existir**
  no ambiente real do processo.
- Se o arquivo não existe, retorna um erro que `os.IsNotExist` reconhece —
  `loadEnvFile` trata isso como não-erro (arquivo `.env` é opcional).

Resultado prático: variável já exportada no shell > `.env` local > config
global. A primeira fonte que definir uma chave "trava" ela; as posteriores
não sobrescrevem.

### 2.2 `ensureProviderChoice()` — `main.go:128`

```go
func ensureProviderChoice() error {
    if os.Getenv("HARNESS_PROVIDER") != "" { return nil }
    if !term.IsTerminal(int(os.Stdin.Fd())) { return nil }
    choice, err := promptProviderChoice(os.Stdin)
    ...
    path, err := saveGlobalConfigValue("HARNESS_PROVIDER", choice)
    ...
    os.Setenv("HARNESS_PROVIDER", choice)
    return nil
}
```

1. Se `HARNESS_PROVIDER` já está setado (por real env var, `.env` local, ou
   config global — qualquer um dos três que o passo 2.1 já resolveu),
   **não faz nada** e retorna.
2. Se stdin não é um terminal real (`term.IsTerminal`, de
   `golang.org/x/term`) — caso de CI/pipe — também não faz nada. Nesse
   caso `buildProvider()` vai usar o default dela mesma (Anthropic).
3. Caso contrário (interativo, sem escolha prévia): chama
   `promptProviderChoice(os.Stdin)` (`main.go:156`), que imprime o menu em
   `os.Stderr`, lê uma linha via `bufio.NewReader(r).ReadString('\n')`, e
   decide:
   - `"2"`, `"ollama"`, `"openai-compat"` → retorna `"ollama"`
   - qualquer outra coisa, incluindo linha vazia (Enter) → retorna
     `"anthropic"`
4. Chama `saveGlobalConfigValue("HARNESS_PROVIDER", choice)` (`main.go:249`,
   detalhado na seção 2.4) para persistir a escolha em
   `~/.config/merlot/.env`.
5. Chama `os.Setenv("HARNESS_PROVIDER", choice)` — isso é o que faz o
   `buildProvider()` logo em seguida, **na mesma execução**, já enxergar a
   escolha, sem precisar reiniciar o processo.

### 2.3 `buildProvider()` — `main.go:38`

```go
func buildProvider() (provider.Provider, error) {
    switch os.Getenv("HARNESS_PROVIDER") {
    case "openai-compat", "ollama":
        baseURL := os.Getenv("HARNESS_BASE_URL")  // default "http://localhost:11434/v1"
        model := os.Getenv("HARNESS_MODEL")       // default "qwen2.5-coder"
        return &openaicompat.Adapter{BaseURL: baseURL, APIKey: os.Getenv("HARNESS_API_KEY"), Model: model}, nil
    default:
        apiKey := os.Getenv("ANTHROPIC_API_KEY")
        if apiKey == "" {
            return nil, fmt.Errorf("ANTHROPIC_API_KEY is not set (...)")
        }
        model := os.Getenv("HARNESS_MODEL")       // default "claude-sonnet-4-5"
        return anthropic.New(apiKey, model), nil
    }
}
```

Um `switch` puro sobre `os.Getenv("HARNESS_PROVIDER")`, lido **de novo**
aqui (não reaproveita o valor do passo 2.2 — mas como esse passo já chamou
`os.Setenv`, o valor está lá). Só existe um jeito desta função retornar
erro: `HARNESS_PROVIDER` cair no branch `default` (ou seja, ser `""` ou
qualquer coisa != "ollama"/"openai-compat") **e** `ANTHROPIC_API_KEY` estar
vazia.

### 2.4 `resolveMissingConfig(cause error)` — `main.go:188` (só roda se 2.3 retornou erro)

```go
func resolveMissingConfig(cause error) (provider.Provider, error) {
    if !term.IsTerminal(int(os.Stdin.Fd())) {
        return nil, bootstrapConfigFile(cause)
    }
    fmt.Fprintln(os.Stderr, cause)
    key, err := promptHidden("Enter your Anthropic API key (input hidden): ")
    ...
    path, err := saveGlobalConfigValue("ANTHROPIC_API_KEY", key)
    ...
    os.Setenv("ANTHROPIC_API_KEY", key)
    return buildProvider()   // <- chama buildProvider() DE NOVO
}
```

- **Sem terminal real**: chama `bootstrapConfigFile(cause)`
  (`main.go:228`), que:
  - Se `~/.config/merlot/.env` já existe: retorna o erro original com
    `" (also checked %s)"` apontando o caminho.
  - Se não existe: cria o diretório (`os.MkdirAll`), escreve
    `configTemplate` (constante em `main.go:113`, um `.env` com
    `HARNESS_PROVIDER=anthropic` e `ANTHROPIC_API_KEY=` vazios) com
    permissão `0o600`, e retorna o erro original com uma linha extra
    dizendo onde editar.
  - Esse erro sobe até `run()` → `main()`, que imprime e sai com
    `os.Exit(1)`. **A TUI nunca chega a abrir** nesse caminho.
- **Com terminal real**: chama `promptHidden(...)` (`main.go:214`), que usa
  `term.ReadPassword(int(os.Stdin.Fd()))` — lê uma linha do terminal **sem
  ecoar os caracteres na tela** (comportamento igual a prompt de senha de
  `sudo`). Depois:
  - `saveGlobalConfigValue("ANTHROPIC_API_KEY", key)` grava a chave (ver
    abaixo).
  - `os.Setenv("ANTHROPIC_API_KEY", key)` — igual ao passo 2.2, faz a
    chave existir no ambiente do processo atual.
  - Chama `buildProvider()` de novo — dessa vez com sucesso — e retorna o
    `provider.Provider` construído. `run()` segue adiante **sem reiniciar
    o processo**.

`saveGlobalConfigValue(key, value string)` (`main.go:249`): lê o conteúdo
atual de `~/.config/merlot/.env` (ou usa `configTemplate` se o arquivo não
existe ainda), separa em linhas, procura uma linha que comece com
`"CHAVE="` e substitui; se não encontrar, adiciona uma linha nova; escreve
tudo de volta com `os.WriteFile(..., 0o600)`. Usada tanto pra
`HARNESS_PROVIDER` (passo 2.2) quanto pra `ANTHROPIC_API_KEY` (este passo).

### 2.5 `targetDir()` — `main.go:288`

```go
func targetDir() (string, error) {
    if len(os.Args) > 1 {
        abs, err := filepath.Abs(os.Args[1])
        info, err := os.Stat(abs)
        if !info.IsDir() { return "", fmt.Errorf(...) }
        return abs, nil
    }
    return os.Getwd()
}
```

Se `merlot` foi chamado com um argumento (`merlot ./algum/lugar`), resolve
esse argumento pra caminho absoluto e confirma que é um diretório de fato
existente. Sem argumento, usa `os.Getwd()` (o diretório atual do processo).
Esse valor vira `a.WorkDir` — é a raiz que toda tool (`Read`, `Write`,
`Edit`, `Bash`, `Grep`, `Glob`) vai usar pra resolver caminhos relativos.

### 2.6 Montagem do `Agent`

```go
a := agent.New(p, buildTools(workDir), permission.NewRuleGate(permission.DefaultRules))
a.WorkDir = workDir
```

- `agent.New(p, tools, gate)` (`internal/agent/loop.go:46`): monta um
  `*Agent{Provider: p, Tools: tools, Gate: gate, ReadFiles: map vazio}`.
  Não seta `WorkDir` (feito na linha seguinte) nem `MaxIterations` (fica
  zero, e `maxIterations()` trata `<=0` como "usa o default de 30").
- `buildTools(workDir)` (`main.go:63`): cria um `tool.NewRegistry()` e
  registra as 6 tools, cada uma como `&tool.XxxTool{WorkDir: workDir}`.
  `Registry.Register` (`internal/tool/tool.go:33`) simplesmente guarda
  `r.tools[t.Name()] = t` num `map[string]Tool` — a chave é o que
  `t.Name()` retorna (`"Read"`, `"Write"`, etc.), que é exatamente o nome
  que o modelo vai usar pra chamar a tool.

### 2.7 Montagem e início da TUI

```go
model := tui.NewModel(a)
prog := tea.NewProgram(model, tea.WithAltScreen())
model.SetProgram(prog)
_, err = prog.Run()
```

- `tui.NewModel(a)` (`internal/tui/model.go:86`): cria o `textinput.Model`
  (foco ativo, placeholder "Ask the agent to do something..."), um
  `viewport.Model` provisório (80x20, será redimensionado no primeiro
  `WindowSizeMsg`), monta o `*Model{agent: a, ...}`, e chama
  `m.appendLog(entrySystem, "Type a message...")` pra deixar a primeira
  linha do log já escrita.
- `tea.NewProgram(model, tea.WithAltScreen())`: cria o programa Bubble Tea
  (ainda não roda nada).
- `model.SetProgram(prog)` (`internal/tui/model.go:106`): guarda o
  ponteiro do `*tea.Program` dentro do `Model`, porque goroutines de fundo
  (rodando dentro de `tea.Cmd`s) vão precisar chamar `prog.Send(...)` pra
  mandar mensagens de volta pro loop de `Update` — é o único jeito seguro
  de um `tea.Cmd` "falar" com o modelo sem mutar o `Model` diretamente de
  outra goroutine.
- `prog.Run()`: entra no loop de eventos do Bubble Tea. Isso **bloqueia**
  até o programa sair (Ctrl+C duas vezes, `tea.Quit`, ou erro fatal). A
  primeira coisa que o Bubble Tea faz é chamar `model.Init()`
  (`internal/tui/model.go:110`), que retorna `textinput.Blink` (o comando
  que faz o cursor do input piscar) — e envia um `tea.WindowSizeMsg` com o
  tamanho real do terminal, que é a primeira mensagem processada por
  `Update` (ver seção 4).

Se `loadEnv`, `ensureProviderChoice`, `buildProvider`+`resolveMissingConfig`
ou `targetDir` falharem, **a TUI nunca chega a ser construída** — o erro
sobe puro até `main()`.

---

## 3. Modelo de concorrência da TUI

Isso é fundamental pra entender a ordem de chamadas depois que a TUI está
rodando: existem **duas goroutines** em jogo o tempo todo.

1. **A goroutine do loop de eventos do Bubble Tea** — roda `Update` e
   `View` continuamente. É a única que pode ler/escrever campos do
   `*Model` diretamente (`m.processing`, `m.pendingAsk`, `m.cancelTurn`,
   `m.log`, etc.) sem risco de corrida.
2. **A goroutine do `tea.Cmd` disparado por Enter** (`runTurnCmd`, ver
   seção 4.2) — é onde `agent.RunTurn` de fato executa, incluindo toda
   chamada de rede (`Provider.Complete`) e toda execução de tool
   (`Bash` incluso). Essa goroutine **nunca** escreve direto num campo do
   `*Model`; ela só manda mensagens via `m.program.Send(...)`, que voltam
   pro loop de eventos e são processadas por `Update` de forma serializada.

A garantia de que isso é seguro (sem *data race*) vem de que tudo que a
goroutine 2 precisa ler (`ctx`, `cancel`, as closures `OnToolCall`/
`OnToolResult`) é **escrito pela goroutine 1 antes de disparar o
`tea.Cmd`** — o próprio ato de o Go criar a goroutine (`go func(){...}()`,
internamente no runtime do Bubble Tea) já garante que tudo escrito antes
desse ponto está visível dentro dela.

---

## 4. Ciclo de vida de uma mensagem do usuário

### 4.1 Enter é pressionado → `handleKey` (`internal/tui/update.go:78`)

O Bubble Tea despacha todo `tea.KeyMsg` pra `Update` (`update.go:24`), que
delega pra `handleKey`. Ignorando o caso de já haver um `pendingAsk` (isso
é tratado à parte, seção 4.7), o caminho de uma tecla `enter` é:

```go
case "enter":
    if !m.acceptingInput() { return m, nil }   // bloqueado se já processando ou com prompt pendente
    input := m.textInput.Value()
    if input == "" { return m, nil }
    m.textInput.Reset()
    m.appendLog(entryUser, input)              // linha "you> ..." aparece na tela
    m.processing = true

    ctx, cancel := context.WithCancel(context.Background())
    m.cancelTurn = cancel
    m.agent.OnToolCall = func(name string, in json.RawMessage) {
        m.program.Send(toolCallStartedMsg{name: name, input: in})
    }
    m.agent.OnToolResult = func(name string, result tool.Result) {
        m.program.Send(toolCallFinishedMsg{name: name, result: result})
    }

    return m, m.runTurnCmd(ctx, cancel, input)
```

Tudo isso roda na goroutine do loop de eventos (síncrono). O `ctx`/`cancel`
e as duas closures são atribuídas **aqui**, antes de retornar o
`tea.Cmd` — é o que dá a garantia de segurança mencionada na seção 3.

### 4.2 `runTurnCmd` dispara a goroutine de fundo (`update.go:148`)

```go
func (m *Model) runTurnCmd(ctx context.Context, cancel context.CancelFunc, input string) tea.Cmd {
    return func() tea.Msg {
        defer cancel()
        asker := func(toolName, description string) bool {
            respond := make(chan bool, 1)
            m.program.Send(permissionRequestMsg{toolName: toolName, description: description, respond: respond})
            select {
            case approved := <-respond: return approved
            case <-ctx.Done(): return false
            }
        }
        err := m.agent.RunTurn(ctx, input, asker)
        return turnDoneMsg{err: err}
    }
}
```

O Bubble Tea executa essa função literal (`func() tea.Msg { ... }`) numa
goroutine própria. É aqui, e só aqui, que `agent.RunTurn` é chamado.
`asker` é o `agent.PermissionAsker` concreto passado pra esse turno — sua
implementação está detalhada na seção 4.7.

### 4.3 `agent.RunTurn` — o loop principal (`internal/agent/loop.go:65`)

```go
func (a *Agent) RunTurn(ctx context.Context, userInput string, ask PermissionAsker) error {
    a.History = append(a.History, message.Message{
        Role: message.RoleUser,
        Content: []message.ContentBlock{message.TextBlock{Text: userInput}},
    })

    max := a.maxIterations()   // 30, salvo se a.MaxIterations > 0
    for i := 0; i < max; i++ {
        if err := ctx.Err(); err != nil {
            return fmt.Errorf("agent: turn cancelled: %w", err)
        }

        resp, err := a.Provider.Complete(ctx, provider.CompleteRequest{
            System:   systemPrompt,
            Messages: a.History,
            Tools:    a.Tools.Definitions(),
        })
        if err != nil { return fmt.Errorf("agent: provider complete: %w", err) }

        a.History = append(a.History, resp.Message)

        if resp.StopReason != provider.StopToolUse {
            return nil   // resposta final já está no fim de a.History
        }

        var results []message.ContentBlock
        for _, block := range resp.Message.Content {
            call, ok := block.(message.ToolCallBlock)
            if !ok { continue }
            results = append(results, a.executeToolCall(ctx, call, ask))
        }

        if len(results) == 0 { return nil }

        a.History = append(a.History, message.Message{Role: message.RoleUser, Content: results})
    }

    return fmt.Errorf("agent: hit the %d-iteration limit without finishing the turn", max)
}
```

Passo a passo de **uma iteração** desse `for`:

1. Checa `ctx.Err()` — se o usuário cancelou (Ctrl+C, seção 4.11), sai
   imediatamente com erro.
2. Chama `a.Provider.Complete(ctx, req)`. `req.Tools` vem de
   `a.Tools.Definitions()` (`internal/tool/tool.go:42`), que itera o
   `map[string]Tool` do registry e monta um
   `[]provider.ToolDefinition{Name, Description, InputSchema}` por tool —
   é isso que o modelo recebe como "ferramentas disponíveis" a cada
   chamada (o `InputSchema` de cada tool é o JSON Schema literal definido
   em cada arquivo, ex. `internal/tool/read.go:27`).
3. A resposta (`resp.Message`) é anexada ao histórico **incondicionalmente**,
   antes mesmo de saber se ela tem texto ou tool calls.
4. Se `resp.StopReason` não for `provider.StopToolUse` (ou seja, o modelo
   parou por `end_turn` ou `max_tokens`), a função retorna `nil` — fim do
   turno, a resposta final é o último `Message` em `a.History`.
5. Caso contrário, itera `resp.Message.Content` procurando blocos do tipo
   `message.ToolCallBlock` (ignora `TextBlock`s que vierem junto — um
   modelo pode mandar texto explicando o que vai fazer *e* uma tool call
   no mesmo turno). Para cada `ToolCallBlock`, chama
   `a.executeToolCall(ctx, call, ask)` **sequencialmente** (nunca em
   paralelo — ver seção 4.5) e acumula o `message.ContentBlock` retornado
   em `results`.
6. Se nenhuma tool call foi de fato encontrada (`results` vazio, caso
   patológico de `StopReason == tool_use` sem blocos de fato), encerra o
   turno pra não girar em vazio.
7. Empacota todos os `results` (um ou mais `ToolResultBlock`) numa única
   `message.Message{Role: RoleUser, Content: results}` e anexa ao
   histórico. **Essa mensagem representa "aqui estão os resultados de
   todas as tools que você pediu"** — o loop então volta ao passo 1, ou
   seja, chama `Provider.Complete` de novo com esse histórico já
   estendido.
8. Se o `for` rodar `max` vezes (default 30) sem o modelo terminar,
   retorna um erro dedicado — teto duro contra loop infinito.

### 4.4 `Provider.Complete` — o que acontece dentro de cada adapter

Isso é uma chamada HTTP síncrona. Detalhado por completo na seção 6. Em
resumo, cada adapter faz: `mensagens canônicas → JSON no formato do
provedor → POST HTTP → parse da resposta → mensagem canônica de volta`.

### 4.5 `executeToolCall` (`internal/agent/loop.go:116`) — uma tool call por vez

```go
func (a *Agent) executeToolCall(ctx context.Context, call message.ToolCallBlock, ask PermissionAsker) message.ContentBlock {
    finish := func(result tool.Result) message.ContentBlock {
        if a.OnToolResult != nil { a.OnToolResult(call.Name, result) }
        return message.ToolResultBlock{ToolCallID: call.ID, Content: result.Content, IsError: result.IsError}
    }

    t, ok := a.Tools.Get(call.Name)
    if !ok { return finish(tool.ErrorResultf("unknown tool %q", call.Name)) }

    if a.OnToolCall != nil { a.OnToolCall(call.Name, call.Input) }

    if denied, deniedResult := a.checkReadBeforeWrite(call); denied {
        return finish(deniedResult)
    }

    decision, description, err := a.Gate.Check(call.Name, call.Input)
    if err != nil { return finish(tool.ErrorResultf("permission check failed: %v", err)) }

    switch decision {
    case permission.Deny:
        return finish(tool.ErrorResultf("denied by permission rules: %s", description))
    case permission.Ask:
        if !ask(call.Name, description) {
            return finish(tool.ErrorResultf("user denied permission for this tool call"))
        }
    }

    result, err := t.Execute(ctx, call.Input)
    if err != nil { return finish(tool.ErrorResultf("tool execution error: %v", err)) }

    if call.Name == "Read" && !result.IsError {
        if path := extractPath(call.Input); path != "" {
            a.ReadFiles[tool.ResolvePath(a.WorkDir, path)] = true
        }
    }

    return finish(result)
}
```

Ordem exata das checagens, pra uma chamada `call` (ex.: `Edit` em
`foo.go`):

1. **`a.Tools.Get(call.Name)`** (`internal/tool/tool.go:37`) — lookup no
   `map[string]Tool` do registry pelo nome exato que o modelo mandou
   (`"Edit"`). Se não existe (nome inventado/typo do modelo), retorna erro
   imediatamente — **nem chega a chamar `OnToolCall`**.
2. **`a.OnToolCall(call.Name, call.Input)`** — se setado (só é setado
   depois que a TUI existe, ver seção 4.1), dispara aqui, *antes* de
   qualquer checagem de permissão. É por isso que a TUI mostra a linha
   `→ Edit(...)` mesmo que a permissão ainda não tenha sido concedida (a
   pergunta de permissão aparece **depois** dessa linha, seção 4.7).
3. **`a.checkReadBeforeWrite(call)`** (`loop.go:168`) — só age se
   `call.Name` for `"Write"` ou `"Edit"`:
   - Extrai `path` do JSON de input (`extractPath`, `loop.go:191`, um
     `json.Unmarshal` simples num struct só com campo `Path`).
   - Resolve pra caminho absoluto via `tool.ResolvePath(a.WorkDir, path)`
     (mesma função que as tools usam internamente — ver seção 5 — pra
     garantir que a checagem bate exatamente com o arquivo que a tool vai
     de fato tocar).
   - Se for `Write` e o arquivo **não existir ainda** (`os.Stat` falha):
     libera sem checar leitura prévia (criar arquivo novo não precisa ter
     sido lido).
   - Senão, checa `a.ReadFiles[resolved]` — um `map[string]bool` que só é
     populado no passo 6 abaixo, quando uma chamada `Read` bem-sucedida
     acontece nesta mesma sessão. Se o caminho não estiver nesse mapa,
     nega a chamada com uma mensagem de erro explicando o motivo — **sem
     nunca chegar a consultar o gate de permissão nem executar a tool**.
4. **`a.Gate.Check(call.Name, call.Input)`** — delega pro
   `permission.RuleGate` (detalhado na seção 5.7). Retorna
   `Allow`/`Ask`/`Deny` mais uma descrição textual.
5. Conforme a decisão:
   - `Deny`: retorna erro, tool nunca executa.
   - `Ask`: chama `ask(call.Name, description)` — essa é a função `asker`
     construída em `runTurnCmd` (seção 4.2), que manda
     `permissionRequestMsg` pra TUI e **bloqueia** essa goroutine (não a
     da UI) até receber `true`/`false` pelo canal `respond`, ou até
     `ctx.Done()` (Ctrl+C). Se vier `false`, retorna erro sem executar.
   - `Allow`: segue direto.
6. **`t.Execute(ctx, call.Input)`** — só chega aqui se passou por todas as
   checagens acima. É a execução de fato da tool (detalhado por tool na
   seção 5). Se retornar um erro Go (não um `Result{IsError: true}`, que é
   diferente — ver seção 5), embrulha como resultado de erro.
7. Se `call.Name == "Read"` e o resultado não é erro: marca
   `a.ReadFiles[caminho resolvido] = true`. É a **única** forma desse mapa
   ser populado — e é por isso que `Write`/`Edit` num arquivo exigem um
   `Read` bem-sucedido antes, na mesma sessão.
8. `finish(result)` — dispara `a.OnToolResult(call.Name, result)` se
   setado (manda `toolCallFinishedMsg` pra TUI) e converte o
   `tool.Result{Content, IsError}` num `message.ToolResultBlock{ToolCallID,
   Content, IsError}` — é esse valor que volta pro `for` da seção 4.3 e
   entra no array `results`.

### 4.6 O gate de permissão em detalhe (`internal/permission/rules.go:43`)

```go
func (g *RuleGate) Check(toolName string, input json.RawMessage) (Decision, string, error) {
    best := Ask
    matched := false
    for _, r := range g.Rules {
        if r.ToolName != toolName { continue }
        ok, err := matchesPattern(toolName, r.Pattern, input)
        if err != nil { return Ask, "", err }
        if !ok { continue }
        matched = true
        if r.Decision == Deny { return Deny, describe(toolName, input), nil }  // deny vence na hora
        if r.Decision == Allow && best != Deny { best = Allow }
    }
    if !matched { return Ask, describe(toolName, input), nil }
    if best == Allow { return Allow, "", nil }
    return Ask, describe(toolName, input), nil
}
```

Com `permission.DefaultRules` (as regras usadas em produção,
`rules.go:25`):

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

Como não há `Pattern` em nenhuma regra padrão, `matchesPattern` retorna
`true` pra qualquer input (early-return em `rules.go:78`: `if pattern ==
"" { return true, nil }`). Então, na prática, com as regras padrão: uma
única regra bate por tool, e a decisão dela é a decisão final — `Read`/
`Grep`/`Glob` sempre `Allow` (sem pedir nada), `Write`/`Edit`/`Bash` sempre
`Ask`. O loop de "deny vence" e "match por padrão de comando/glob" só entra
em ação se regras adicionais (com `Pattern` e/ou `Deny`) forem configuradas
— hoje isso não acontece em lugar nenhum do código, mas a função já
suporta.

### 4.7 O pedido de permissão chegando na TUI

Quando `executeToolCall` chama `ask(call.Name, description)` (que é a
closure `asker` de `runTurnCmd`, seção 4.2):

1. `asker` cria `respond := make(chan bool, 1)`.
2. Chama `m.program.Send(permissionRequestMsg{toolName, description,
   respond})` — isso enfileira a mensagem no loop de eventos do Bubble
   Tea, de forma thread-safe (é justamente pra isso que `program.Send`
   existe).
3. Bloqueia em `select { case approved := <-respond: ...; case
   <-ctx.Done(): ... }`.
4. Do outro lado, a goroutine da UI processa essa mensagem em `Update`
   (`update.go:41`):
   ```go
   case permissionRequestMsg:
       m.pendingAsk = &pendingPermission{toolName: msg.toolName, description: msg.description, respond: msg.respond}
       m.appendLog(entryPermission, fmt.Sprintf("permission needed for %s: %s  [y/n]", ...))
       return m, nil
   ```
   Isso faz `m.acceptingInput()` (`model.go:114`) passar a retornar
   `false` — o campo de texto para de aceitar Enter normal.
5. O usuário aperta `y`/`n`/`esc`. `handleKey` (`update.go:78`) detecta
   `m.pendingAsk != nil` primeiro e trata essas teclas via
   `resolvePending(approved)` (`update.go:133`):
   ```go
   func (m *Model) resolvePending(approved bool) {
       pending := m.pendingAsk
       m.pendingAsk = nil
       m.appendLog(entryPermission, fmt.Sprintf("  %s: %s", verdict, pending.toolName))
       pending.respond <- approved
   }
   ```
   O envio `pending.respond <- approved` é o que desbloqueia o `select` no
   passo 3, na goroutine de fundo — e `executeToolCall` (seção 4.5, passo
   5) recebe o valor como retorno de `ask(...)`.

Como as tool calls dentro de um turno rodam **sequencialmente** (seção
4.3, passo 5), nunca existe mais de um `pendingAsk` ao mesmo tempo — a UI
não precisa lidar com múltiplos prompts simultâneos.

### 4.8 Execução real de uma tool

Coberto tool a tool na seção 5. Toda tool implementa a interface:

```go
type Tool interface {
    Name() string
    Description() string
    InputSchema() json.RawMessage
    Execute(ctx context.Context, input json.RawMessage) (Result, error)
}
```

`Execute` recebe o `ctx` que vem originalmente de `RunTurn` (propagado sem
alteração até aqui) — é o que permite `Bash` respeitar um timeout via
`context.WithTimeout` derivado desse mesmo `ctx` (seção 5.4), e permite
Ctrl+C (que cancela o `ctx` raiz do turno) interromper uma tool em
execução.

### 4.9 Resultado agregado de volta ao histórico

De volta em `RunTurn` (seção 4.3, passo 7): todos os `message.ContentBlock`
retornados por `executeToolCall` (um por tool call do turno atual) são
empacotados numa única `message.Message{Role: RoleUser, Content: results}`
e anexados a `a.History`. Do ponto de vista do protocolo com o modelo,
essa mensagem representa "aqui estão os resultados de tudo que você
pediu" — cada adapter depois traduz isso pro formato de wire dele (seção
6): a Anthropic mantém isso como um único array de blocos `tool_result`
dentro de uma mensagem `user`; o OpenAI-compatible explode em várias
mensagens `role: "tool"` separadas, uma por resultado.

### 4.10 Repetição do loop / condição de parada

O `for` da seção 4.3 volta ao topo: chama `Provider.Complete` de novo, já
com o histórico estendido pelos resultados das tools. Isso se repete até
que:
- O modelo retorne `StopReason != tool_use` (respondeu com texto puro,
  terminou o turno) — caminho feliz.
- `ctx` seja cancelado (Ctrl+C) — retorna erro de cancelamento.
- 30 iterações se esgotem sem o modelo terminar — retorna erro de teto de
  iteração.
- `Provider.Complete` retornar um erro de rede/API — propaga direto.

### 4.11 Retorno final e renderização na TUI

Quando `agent.RunTurn` retorna (com ou sem erro), a função literal de
`runTurnCmd` (seção 4.2) devolve `turnDoneMsg{err: err}` como o valor de
retorno do `tea.Cmd` — o Bubble Tea automaticamente entrega isso pro
próximo `Update`:

```go
case turnDoneMsg:
    m.processing = false
    m.cancelTurn = nil
    if msg.err != nil {
        m.err = msg.err
        m.appendLog(entryError, msg.err.Error())
    } else if len(m.agent.History) > 0 {
        last := m.agent.History[len(m.agent.History)-1]
        if text := last.Text(); text != "" {
            m.appendLog(entryAssistant, text)
        }
    }
    return m, nil
```

`m.processing = false` reabilita o campo de texto
(`acceptingInput()` volta a `true`). Se não houve erro, pega a **última**
mensagem de `a.agent.History` (que, pelo fluxo da seção 4.3, é a resposta
final de texto do modelo) e extrai o texto via `Message.Text()`
(`internal/message/message.go`, concatena todos os `TextBlock` da
mensagem) — essa string vira a linha `agent> ...` no log.

**Ctrl+C durante o processamento**: `handleKey` (`update.go:93`) trata
`"ctrl+c"` chamando `m.cancelTurn()` se `m.processing` for `true` — isso
cancela o `ctx` raiz criado no passo 4.1, que se propaga: `ctx.Err()`
passa a retornar não-nil na próxima checagem em `RunTurn` (seção 4.3,
passo 1), qualquer `t.Execute` em andamento que respeite `ctx` é
interrompido (ex.: `exec.CommandContext` do `Bash`), e o `select` dentro de
`asker` (seção 4.7) também é liberado via `<-ctx.Done()` se houver um
prompt de permissão pendente. Um segundo Ctrl+C (com `m.processing ==
false`) dispara `tea.Quit`.

---

## 5. Cada tool em detalhe

Todas resolvem caminho relativo via `resolvePath(workDir, path)`
(`internal/tool/path.go:7`): se `path` já é absoluto, só limpa
(`filepath.Clean`); senão, junta com `workDir` e limpa. A versão exportada
`tool.ResolvePath` é a mesma função, usada pelo `agent` (seção 4.5) pra
garantir que a checagem de "já foi lido" bate com o caminho real que a
tool usa.

### 5.1 `Read` (`internal/tool/read.go`)

Input: `{path, offset?, limit?}`. `Execute`:
1. Decodifica o JSON num `readInput`; erro de parse ou `path` vazio →
   `ErrorResultf` (não é erro Go, é um `Result{IsError:true}`).
2. `os.Open(caminho resolvido)`.
3. Varre linha a linha com `bufio.Scanner` (buffer até 1MB por linha),
   contando `lineNo`; pula linhas antes de `offset` (default 1); escreve
   linhas formatadas como `"%6d\t%s\n"` (número + tab + conteúdo) num
   `strings.Builder`, até atingir `limit` (default 2000) linhas escritas.
4. Se nenhuma linha foi escrita (arquivo vazio ou offset além do fim),
   retorna erro.
5. Retorna `Result{Content: texto formatado}`.

### 5.2 `Write` (`internal/tool/write.go`)

Input: `{path, content}`. `Execute`:
1. Valida `path` não vazio.
2. `os.MkdirAll` no diretório-pai do caminho resolvido.
3. `os.WriteFile(caminho, content, 0o644)` — sobrescreve sem pedir
   confirmação a nível de tool (a exigência de "precisa ter lido antes" é
   inteiramente responsabilidade do `agent`, seção 4.5 passo 3 — a tool em
   si não sabe nem se importa se o arquivo já existia).
4. Retorna `Result{Content: "wrote " + caminho}`.

### 5.3 `Edit` (`internal/tool/edit.go`)

Input: `{path, old_string, new_string, replace_all?}`. `Execute`:
1. Valida `path` não vazio e `old_string != new_string`.
2. Lê o arquivo inteiro (`os.ReadFile`).
3. `strings.Count(conteúdo, old_string)`:
   - `0` ocorrências → erro ("not found").
   - `>1` ocorrências e `!replace_all` → erro pedindo mais contexto ou
     `replace_all`.
4. Substitui: `strings.ReplaceAll` se `replace_all`, senão
   `strings.Replace(..., 1)` (só a primeira, que nesse ponto já se sabe
   ser a única).
5. Escreve de volta com `os.WriteFile`.

### 5.4 `Bash` (`internal/tool/bash.go`)

Input: `{command, timeout_ms?}`. `Execute`:
1. Timeout: `timeout_ms` se >0, senão `2 * time.Minute`.
2. `runCtx, cancel := context.WithTimeout(ctx, timeout)` — deriva do `ctx`
   que veio de `RunTurn`, então **tanto** o timeout local **quanto** um
   cancelamento externo (Ctrl+C) derrubam o comando.
3. `exec.CommandContext(runCtx, "sh", "-c", command)`, com
   `cmd.Dir = WorkDir` — roda de fato dentro do diretório-alvo.
4. Stdout e stderr combinados no mesmo `bytes.Buffer`.
5. `cmd.Run()` bloqueia até terminar, timeout, ou cancelamento.
6. Trunca a saída em 30.000 bytes, anexando um aviso se truncou.
7. Se o contexto expirou por timeout: retorna erro com "[command timed out
   after Xs]".
8. Se saiu com código != 0 (`*exec.ExitError`): retorna erro com "[exit
   status N]".
9. Caso contrário: `Result{Content: saída}` sem erro.

### 5.5 `Grep` (`internal/tool/grep.go`)

Input: `{pattern, path?, glob?}`. Implementação em Go puro (sem depender
de `rg` externo). `Execute`:
1. Compila `pattern` como regex RE2 (`regexp.Compile`).
2. Resolve `root` (diretório de busca) via `resolvePath`.
3. `filepath.WalkDir(root, ...)`:
   - Pula diretórios `.git` (`filepath.SkipDir`).
   - Para de vez (`filepath.SkipAll`) ao atingir 200 matches
     (`maxGrepMatches`).
   - Se `glob` foi passado, filtra cada arquivo por
     `doublestar.Match(glob, caminho relativo em formato slash)`.
   - Abre o arquivo, lê os primeiros 512 bytes pra checar se tem byte nulo
     (`isProbablyBinary`) — se sim, pula (evita gastar tempo grepando
     binário).
   - Volta o cursor pro início (`f.Seek(0,0)`) e varre linha a linha com
     `bufio.Scanner`, testando `re.MatchString` em cada linha; a cada
     match, escreve `"caminho:linha:conteúdo\n"`.
4. Se zero matches: `Result{Content: "no matches"}`.
5. Se bateu no teto de 200: acrescenta um aviso ao final do texto.

### 5.6 `Glob` (`internal/tool/glob.go`)

Input: `{pattern, path?}`. `Execute`:
1. Resolve `base` (diretório-raiz) via `resolvePath`.
2. Monta `fullPattern = base + "/" + pattern` (em formato slash) e chama
   `doublestar.FilepathGlob(fullPattern)` — suporta `**`.
3. Pra cada resultado, `os.Stat` pra pegar `ModTime` e descartar
   diretórios.
4. Ordena por `ModTime` decrescente (`sort.Slice`).
5. Corta em 100 resultados (`maxGlobResults`).
6. Retorna um resultado por linha.

### 5.7 Gate de permissão — já coberto na seção 4.6.

---

## 6. Cada adapter de provider em detalhe

Ambos implementam `provider.Provider` (`internal/provider/provider.go:49`):
```go
type Provider interface {
    Name() string
    Capabilities() Capabilities
    Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
}
```
`Complete` é **não-streaming**: só retorna quando o modelo termina de
gerar a resposta inteira.

### 6.1 `anthropic.Adapter.Complete` (`internal/provider/anthropic/adapter.go:151`)

1. `toWireMessages(req.Messages)` (`adapter.go:104`): pra cada
   `message.Message`, mapeia cada `ContentBlock`:
   - `TextBlock` → `{"type": "text", "text": ...}`
   - `ToolCallBlock` → `{"type": "tool_use", "id", "name", "input"}`
   - `ToolResultBlock` → `{"type": "tool_result", "tool_use_id",
     "content", "is_error"}`
2. Monta `wireRequest{Model, MaxTokens (default 4096), System, Messages,
   Tools}` — `Tools` vindo de `req.Tools`, cada um virando
   `{"name", "description", "input_schema"}`.
3. `json.Marshal`, depois `POST {baseURL}/v1/messages` com headers
   `Content-Type: application/json`, `x-api-key: <APIKey>`,
   `anthropic-version: 2023-06-01`.
4. Lê o corpo da resposta, decodifica em `wireResponse{Content, StopReason,
   Error}`.
5. Se status HTTP != 200: retorna erro (usando `wireResponse.Error` se
   presente).
6. `fromWireMessage(wresp.Content)` (`adapter.go:123`): reconstrói um
   `message.Message{Role: RoleAssistant}` — blocos `"text"` viram
   `TextBlock`, blocos `"tool_use"` viram `ToolCallBlock` (se `Input` vier
   nulo, normaliza pra `{}`).
7. `toStopReason` mapeia `"tool_use"→StopToolUse`,
   `"max_tokens"→StopMaxTokens`, qualquer outra coisa (inclusive
   `"end_turn"`, `"stop_sequence"`) → `StopEndTurn`.

### 6.2 `openaicompat.Adapter.Complete` (`internal/provider/openaicompat/adapter.go:164`)

1. `toWireMessages(req.System, req.Messages)` (`adapter.go:95`):
   - Se `System != ""`, insere `{"role": "system", "content": System}`
     como a primeira mensagem.
   - Pra cada `message.Message`: se ela contém `ToolResultBlock`(s),
     **explode** em uma mensagem `{"role": "tool", "content", "tool_call_id"}`
     **por resultado** (o formato OpenAI não agrupa múltiplos resultados
     numa mensagem só, diferente da Anthropic).
   - Senão, é uma mensagem normal de `user`/`assistant`: concatena todo
     `TextBlock.Text` no campo `content`, e todo `ToolCallBlock` vira uma
     entrada em `tool_calls[]` com `function.arguments` sendo o JSON
     **serializado como string** (não objeto aninhado — particularidade
     do formato OpenAI).
2. Monta `wireRequest{Model, Messages, Tools}` — cada tool vira
   `{"type": "function", "function": {"name", "description",
   "parameters"}}`.
3. `POST {BaseURL}/chat/completions`, com `Authorization: Bearer <APIKey>`
   só se `APIKey != ""` (Ollama tipicamente não precisa).
4. Decodifica `wireResponse{Choices[], Error}`; usa só `Choices[0]`.
5. `fromWireMessage(choice.Message)` (`adapter.go:138`): se `Content !=
   ""`, vira um `TextBlock`; cada `ToolCalls[]` vira um `ToolCallBlock`
   (fazendo `json.RawMessage(tc.Function.Arguments)` — ou seja, faz o
   caminho inverso da serialização do passo 1, tratando a string de volta
   como JSON).
6. `toStopReason` mapeia `"tool_calls"→StopToolUse`,
   `"length"→StopMaxTokens`, resto → `StopEndTurn`.

Os dois adapters são comprovadamente equivalentes no que produzem
(mesmo `CompleteResponse` canônico pra cenários equivalentes) pelo teste
de contrato em `internal/provider/providertest/contract.go`, rodado contra
ambos em `adapter_test.go` de cada um.

---

## 7. Trace completo de um exemplo concreto

Cenário: usuário já configurado (chave já salva), roda `merlot .` num
projeto, e digita: **"corrige o typo em main.go"** — supondo que o modelo
decida ler o arquivo, editar, e responder.

```
1.  $ merlot .
2.  main() → run()
3.  run() → loadEnv()               [.env local (nada aqui) + ~/.config/merlot/.env → ANTHROPIC_API_KEY já setada]
4.  run() → ensureProviderChoice()  [HARNESS_PROVIDER já setado → no-op]
5.  run() → buildProvider()         [sucesso: retorna *anthropic.Adapter]
6.  run() → targetDir()             [sem argumento extra além de "." → resolve pra cwd absoluto]
7.  run() → agent.New(...) + buildTools(...)   [Registry com as 6 tools]
8.  run() → tui.NewModel(a) → tea.NewProgram(...) → model.SetProgram(prog)
9.  run() → prog.Run()              [bloqueia; Init() dispara textinput.Blink; 1º WindowSizeMsg redimensiona o viewport]

--- usuário digita e aperta Enter ---

10. Update(tea.KeyMsg) → handleKey()
11. handleKey: appendLog(entryUser, "corrige o typo em main.go")
12. handleKey: cria ctx/cancel, seta m.cancelTurn, seta a.OnToolCall/OnToolResult
13. handleKey: retorna runTurnCmd(ctx, cancel, input) como tea.Cmd

--- nova goroutine (a do tea.Cmd) ---

14. runTurnCmd: monta `asker`, chama agent.RunTurn(ctx, input, asker)
15. RunTurn: History += {user, "corrige o typo em main.go"}
16. RunTurn: loop iteração 1 → Provider.Complete(ctx, {System, History, Tools=[Read,Write,Edit,Bash,Grep,Glob]})
17. anthropic.Adapter.Complete: toWireMessages → POST /v1/messages → resposta com tool_use "Read" em main.go
18. RunTurn: History += resposta do modelo (contém ToolCallBlock{Name:"Read", Input:{"path":"main.go"}})
19. RunTurn: StopReason == tool_use → itera blocos → executeToolCall(call Read)

20. executeToolCall: Tools.Get("Read") → OK
21. executeToolCall: a.OnToolCall("Read", {"path":"main.go"}) → program.Send(toolCallStartedMsg) → UI mostra "→ Read(...)"
22. executeToolCall: checkReadBeforeWrite → não é Write/Edit, no-op
23. executeToolCall: Gate.Check("Read", ...) → regra padrão Read=Allow → decision=Allow (sem pedir nada)
24. executeToolCall: ReadTool.Execute → lê main.go do disco, formata com números de linha
25. executeToolCall: marca a.ReadFiles["/caminho/absoluto/main.go"] = true
26. executeToolCall: finish(result) → a.OnToolResult("Read", result) → program.Send(toolCallFinishedMsg) → UI mostra o conteúdo
27. executeToolCall retorna ToolResultBlock{ToolCallID: "call_1", Content: "...conteúdo...", IsError:false}

28. RunTurn: results = [esse ToolResultBlock] → History += {user, results}

29. RunTurn: loop iteração 2 → Provider.Complete(ctx, {..., History já com o conteúdo do arquivo})
30. anthropic.Adapter.Complete → resposta com tool_use "Edit" (old_string/new_string do typo)
31. RunTurn: History += resposta do modelo (ToolCallBlock{Name:"Edit", ...})
32. RunTurn: executeToolCall(call Edit)

33. executeToolCall: Tools.Get("Edit") → OK
34. executeToolCall: OnToolCall("Edit", ...) → UI mostra "→ Edit(...)"
35. executeToolCall: checkReadBeforeWrite → path já está em a.ReadFiles (passo 25) → libera
36. executeToolCall: Gate.Check("Edit", ...) → regra padrão Edit=Ask → decision=Ask, description="edit main.go"
37. executeToolCall: chama ask("Edit", "edit main.go")
       → asker: program.Send(permissionRequestMsg{respond: canal}) → bloqueia no select

--- de volta na goroutine da UI ---
38. Update(permissionRequestMsg): m.pendingAsk = {...} → appendLog "permission needed for Edit: edit main.go [y/n]"
39. usuário aperta "y" → handleKey detecta m.pendingAsk != nil → resolvePending(true)
40. resolvePending: appendLog "approved: Edit" → pending.respond <- true

--- de volta na goroutine do tea.Cmd ---
41. asker recebe true do canal → retorna true pra executeToolCall
42. executeToolCall: EditTool.Execute → lê main.go, substitui a string, escreve de volta no disco
43. executeToolCall: finish(result) → OnToolResult → UI mostra "edited /caminho/main.go"
44. executeToolCall retorna ToolResultBlock{ToolCallID:"call_2", Content:"edited ...", IsError:false}

45. RunTurn: results = [...] → History += {user, results}

46. RunTurn: loop iteração 3 → Provider.Complete(ctx, {..., History com a confirmação da edição})
47. anthropic.Adapter.Complete → resposta com StopReason=end_turn, texto "Corrigi o typo em main.go."
48. RunTurn: History += resposta do modelo (TextBlock só)
49. RunTurn: StopReason != tool_use → return nil (turno terminado)

50. runTurnCmd: retorna turnDoneMsg{err: nil}

--- de volta na goroutine da UI ---
51. Update(turnDoneMsg): m.processing = false; pega a.History[última] → Text() → appendLog(entryAssistant, "Corrigi o typo em main.go.")
52. View() renderiza o log atualizado; input volta a aceitar texto
```

---

## 8. Referência rápida — funções por arquivo, na ordem em que entram em cena

| Ordem | Arquivo | Função | O que faz |
|---|---|---|---|
| 1 | `cmd/merlot/main.go` | `main` | chama `run`, imprime erro e sai se falhar |
| 2 | `cmd/merlot/main.go` | `run` | orquestra todo o startup |
| 3 | `cmd/merlot/main.go` | `loadEnv` → `loadEnvFile` (x2) | carrega `.env` local e global |
| 4 | `cmd/merlot/main.go` | `ensureProviderChoice` → `promptProviderChoice` | escolhe provider em runtime se preciso |
| 5 | `cmd/merlot/main.go` | `buildProvider` | monta `*anthropic.Adapter` ou `*openaicompat.Adapter` |
| 6 | `cmd/merlot/main.go` | `resolveMissingConfig` → `promptHidden`/`bootstrapConfigFile` | pede/gera config faltante |
| 6b | `cmd/merlot/main.go` | `saveGlobalConfigValue` | persiste escolha/chave em `~/.config/merlot/.env` |
| 7 | `cmd/merlot/main.go` | `targetDir` | resolve o diretório-alvo |
| 8 | `internal/tool/tool.go` | `NewRegistry`, `Register` (x6) | monta o registry de tools |
| 9 | `internal/agent/loop.go` | `agent.New` | monta o `*Agent` |
| 10 | `internal/tui/model.go` | `tui.NewModel` | monta o `*Model` da TUI |
| 11 | Bubble Tea (framework) | `tea.NewProgram`, `prog.Run` | inicia o loop de eventos |
| 12 | `internal/tui/model.go` | `Model.Init` | dispara o blink do cursor |
| 13 | `internal/tui/update.go` | `Model.Update` → `handleKey` | trata toda tecla, inclusive Enter |
| 14 | `internal/tui/update.go` | `runTurnCmd` | dispara a goroutine de fundo |
| 15 | `internal/agent/loop.go` | `Agent.RunTurn` | o loop principal do turno |
| 16 | `internal/tool/tool.go` | `Registry.Definitions` | monta a lista de tools pro modelo |
| 17 | `internal/provider/*/adapter.go` | `Adapter.Complete` | chamada HTTP real ao modelo |
| 18 | `internal/agent/loop.go` | `Agent.executeToolCall` | uma tool call, do lookup ao resultado |
| 19 | `internal/agent/loop.go` | `Agent.checkReadBeforeWrite` | regra de leitura prévia |
| 20 | `internal/permission/rules.go` | `RuleGate.Check` → `matchesPattern`/`describe` | decisão de permissão |
| 21 | `internal/tool/*.go` | `XxxTool.Execute` | execução real da tool (seção 5) |
| 22 | `internal/tui/update.go` | `Update` (`permissionRequestMsg`, `toolCallStartedMsg`, `toolCallFinishedMsg`, `turnDoneMsg`) | reflete progresso na tela |
| 23 | `internal/tui/view.go` | `Model.View` → `renderLog` | desenha a tela a cada ciclo |
