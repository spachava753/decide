# Architecture

`decide` is a thin Unix CLI over [`github.com/spachava753/gai/x/classifier`](https://github.com/spachava753/gai). It does not implement HTTP clients, retries, or provider wire schemas; all transport, validation, and response decoding live in `gai`.

## Package layout

```
.
├── main.go                    # Signal handling (SIGINT/SIGTERM), wires cli.DefaultApp(), os.Exit
├── internal/
│   ├── config/                # TOML config file: named model entries, credential references
│   ├── provider/              # Capability matrix, model selection, credential resolution, gai constructors
│   ├── cli/                   # Flag parsing, input/stream readers, batch runner, subcommands, formatters
│   └── skills/                # Embedded agent skill guides (`//go:embed all:data`)
├── skills/decide/SKILL.md     # Minimal discovery stub for `npx skills add`
└── docs/ARCHITECTURE.md       # This document
```

## Data flow

```
stdin / --file / --input / --media
        │
        ▼
  cli flag & input loader  (common.go)
   • Single mode: text, --json-input (UseNumber), or media blocks
   • Batch mode:  --lines or --ndjson (+ optional dot-path --field)
        │
        ▼
  selectModel              (internal/cli/select.go)
   • --use -> -p/--provider -> DECIDE_USE -> DECIDE_PROVIDER -> config [defaults]/default -> auto-detect
   • Loads the config file (internal/config) only when an entry may be used
        │
        ▼
  provider.Resolve         (internal/provider/provider.go)
   • Entry fields, or provider + DECIDE_MODEL/DECIDE_BASE_URL, or auto-detection by question kinds
   • Default model per provider and question kinds
   • CheckKinds against the capability matrix (capabilities.go) -> *CapabilityError (exit 2)
   • Runs credential commands (sh -c via App.RunCommand, memoized) or reads env vars, only after the check
   • Constructs gai classifier (NewOpenAI, NewCloudflare, NewTypeSafe, NewPerplexity, NewLiquid)
        │
        ▼
  execContext.classify     (app.go / batch.go)
   • Applies per-request context.WithTimeout (--timeout / DECIDE_TIMEOUT)
   • Single call or order-preserving worker pool (-c/--concurrency)
   • Calls classifier.Classifier.Classify(ctx, classifier.Request)
        │
        ▼
  Output formatter         (format.go + cmd_*.go)
   • Plain stdout (minimal answer, TSV in ask, raw lines in yes --filter)
   • --json / NDJSON preserving provider json.Number spellings and question order
   • Errors and diagnostics written to stderr only
```

## Model selection, capabilities, and credentials

`internal/config` parses the TOML config file (strict: unknown keys and literal-key fields such as `api_key` are errors). `config.Locate` picks `--config`, `DECIDE_CONFIG`, or `$XDG_CONFIG_HOME/decide/config.toml` (else `$HOME/.config/...`); only an explicitly named file must exist.

`App.selectModel` applies the precedence `--use` > `-p` > `DECIDE_USE` > `DECIDE_PROVIDER` > config `[defaults]` (by question kind) / `default` > environment auto-detection, and hands `provider.Resolve` either a `provider.Entry` or the legacy provider fields. `-p` and `DECIDE_PROVIDER` never read the config, so existing environment-only setups behave as before.

`internal/provider/capabilities.go` holds the capability matrix, mirroring gai's `x/classifier/design.md`. It has two layers:

- **Protocol kinds**: what each gai client can express (OpenAI; System One for TypeSafe and OpenRouter `/api/v1`; Decisions for Perplexity and OpenRouter `/api/alpha`; Cloudflare; Liquid). A kind outside these is `SupportProtocol`.
- **Known models**: per provider route and model name, kinds marked yes or no. A route-level row (`*`) covers OpenRouter Decisions rejecting spans. Unlisted models are `SupportUnknown` and are sent; the provider decides.

`provider.Resolve` runs `CheckKinds` before it resolves any credential, so a request that can't work never runs a credential command or touches the network. Auto-detection walks `provider.Names` and picks the first provider with credentials whose default model has `SupportYes` for every kind. To add a model or provider, update `KnownModels`/`protocolKinds`, `DefaultModel`, `APIKeyEnv`, the `Resolve` switch, the provider docs, and `internal/skills/data/core/references/providers.md`.

Credentials come from an entry's `api_key_command`/`account_id_command`, or, without one, the provider's usual environment variable (via injectable `App.Getenv`). Commands run through injectable `App.RunCommand` (default `runCredentialCommand`: `sh -c`, stdin `/dev/null`, `command_timeout` with the process group killed on timeout, errors with exit status and bounded stderr but never stdout). `App.commandRunner` memoizes each command for the invocation, so batch and concurrent modes run it once. `provider.credential` trims stdout, rejects empty output, and prefixes errors with the entry and field, never the command text (which may embed a token).

OpenRouter uses `gai`'s existing constructors: `perplexity/` and `liquid/` models (or `api = "decisions"`) use `classifier.NewPerplexity` against `https://openrouter.ai/api/alpha`; others use `classifier.NewTypeSafe` against `https://openrouter.ai/api/v1`.

## Error and exit-code model

`App.Run` maps all outcomes to five stable exit codes:

| Code | Constant | Source |
| --- | --- | --- |
| `0` | `ExitOK` | Command succeeded (`yes`: probability >= threshold) |
| `1` | `ExitFalse` | Single-item `yes`: probability < threshold; single-item `box`/`spans`: nothing found |
| `2` | `ExitUsage` | Flag/spec parse errors, config errors, missing input on TTY, missing credentials, `*provider.CapabilityError`, `classifier.ErrUnsupported`, `gai.InvalidParameterErr`, `gai.ErrMissingAPIKey`, `gai.UnsupportedInputModalityErr` |
| `3` | `ExitError` | `gai.ApiErr`, `*classifier.ResponseError`, network/timeout errors, unexpected provider payload shape |
| `4` | `ExitRefused` | Model returned `Answer.Refused == true` |

Threshold comparisons in `yes` and `ask` parse both `--threshold` and `PredicateAnswer.Probability` into `*big.Rat` so decimal boundaries are exact without `float64` rounding.

`formatError` renders `*gai.ApiErr` concisely (`<provider> API error (<status>): <message>`) without echoing request headers or credentials. `execContext.classify` wraps API errors with status 400, 404, or 422 (how providers report a model that can't answer a request) in `modelRejectedError`, which prefixes the model and entry name; the exit code stays `3`. `*classifier.UnsupportedError` renders as `<provider> can't do <feature> (question "<name>")`.

## Flag parsing and testability

Root flag parsing (`app.go`) runs with `pflag.SetInterspersed(false)` so common flags placed before the subcommand are captured into `CommonOpts`. Each subcommand then creates an interspersed `FlagSet` seeded from those values and appends any repeatable flags (`-H`, `--media`), so common flags work in any position.

`App` injects `Stdin`, `Stdout`, `Stderr`, `Getenv`, `IsTTY`, `ReadFile`, `RunCommand`, and `Resolve`. Unit tests swap `Resolve` to return a `classifier.Func` fake, exercising the full CLI pipeline offline with `go test -race ./...`. Tests that cover selection and capability checks call the real `provider.Resolve` (which builds clients without network calls) and then swap in the fake classifier; `RunCommand` is faked, except in `command_test.go`, which runs real `sh -c` commands (no secrets, no network) to test the runner.

## Ordered batch execution

`runBatch` (`internal/cli/batch.go`) streams items lazily from `batchReader` (`--lines` / `--ndjson`) after provider resolution succeeds:

- For `concurrency == 1`, items are read, classified, and emitted sequentially line by line with O(1) memory and no extra goroutines.
- For `concurrency > 1`, a feeder goroutine reads under backpressure from a bounded in-flight window (`2 * concurrency`) while worker goroutines execute `Classify` concurrently and the main goroutine emits completed items strictly in order (`0, 1, 2, ...`).
- Without `--continue-on-error`, the first item error (or context cancellation) cancels the shared batch context and joins all worker goroutines before returning without blocking on an open input pipe. With `--continue-on-error`, errors are emitted per item (as `{"index": ..., "error": ...}` in `--json` mode or diagnostics on stderr with physical 1-based line numbers in plain mode) and the command exits `3` after finishing the stream.

## Embedded agent skills

`internal/skills` uses `//go:embed all:data` to bundle `core/SKILL.md` and `core/references/*.md` into the binary. `decide skills list` and `decide skills get` serve this embedded content so agent documentation always matches the installed binary version. The repository root also carries a minimal discovery stub at `skills/decide/SKILL.md` for `npx skills add`.

## Adding a new subcommand

1. Create `internal/cli/cmd_<name>.go` with `func (a *App) run<Name>(ctx context.Context, opts CommonOpts, args []string) (int, error)`:
   - Create a `pflag.FlagSet`, call `bindCommonFlags(fs, &opts)`, register command-specific flags, parse, and call `finalizeCommonFlags`.
   - Build `[]classifier.Question` and support both single mode (`a.loadSingleInput`) and batch mode (`a.resolveClient` + `a.openBatchReader` + `newBatchReader` + `runBatch`) where applicable.
   - Check `ans.Refused` before reading typed answer fields; return `ExitRefused` on refusal.
   - New question kinds also need a row in the capability matrix (`internal/provider/capabilities.go`) and, if they change defaults, `provider.DefaultModel`.
2. Add JSON output struct(s) in `internal/cli/format.go` preserving `json.Number` fields.
3. Register the subcommand in `App.run` (`internal/cli/app.go`) and add its help text in `internal/cli/help.go`.
4. Add offline tests in `internal/cli/cli_test.go` using `newHarness` and update `internal/skills/data/core/` and `README.md`.
