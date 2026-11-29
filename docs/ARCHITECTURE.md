# Architecture

`decide` is a thin Unix CLI over [`github.com/spachava753/gai/x/classifier`](https://github.com/spachava753/gai). It does not implement HTTP clients, retries, or provider wire schemas; all transport, validation, and response decoding live in `gai`.

## Package layout

```
.
├── main.go                    # Signal handling (SIGINT/SIGTERM), wires cli.DefaultApp(), os.Exit
├── internal/
│   ├── provider/              # Provider auto-detection, default models, env lookup, gai constructors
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
  provider.Resolve         (internal/provider/provider.go)
   • Explicit -p/--provider -> DECIDE_PROVIDER -> env auto-detection by QuestionFamily
   • Explicit -m/--model -> DECIDE_MODEL -> provider + family default
   • Constructs gai classifier (NewOpenAI, NewCloudflare, NewTypeSafe, NewPerplexity)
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

## Provider resolution and question families

`provider.DetectFamily` inspects the built `[]classifier.Question` and classifies each call into one of three families:

- `FamilyStandard` (`Predicate`, `Choice`, `Score`): auto-detects `openai` → `cloudflare` → `typesafe` → `perplexity` → `openrouter`. Defaults to `gpt-6-luna`, `@cf/cloudflare/clef`, `jev-1.13.0`, `pplx-decider-v1.1-27b`, or `typesafe/jev-1.13`.
- `FamilyClairic` (`Extraction`, `Estimate`, `Forecast`): auto-detects `cloudflare` and defaults the model to `@cf/cloudflare/clairic`.
- `FamilyBox` (`Box`): auto-detects `typesafe` and defaults the model to `jev-1.14.0`.

OpenRouter uses `gai`'s existing constructors without extra HTTP code: models starting with `perplexity/` use `classifier.NewPerplexity` against `https://openrouter.ai/api/alpha`, and all other models use `classifier.NewTypeSafe` against `https://openrouter.ai/api/v1`.

API keys are read only from environment variables via injectable `App.Getenv` (never CLI flags) and are never printed in error messages or logs.

## Error and exit-code model

`App.Run` maps all outcomes to five stable exit codes:

| Code | Constant | Source |
| --- | --- | --- |
| `0` | `ExitOK` | Command succeeded (`yes`: probability >= threshold) |
| `1` | `ExitFalse` | Single-item `yes`: probability < threshold |
| `2` | `ExitUsage` | Flag/spec parse errors, missing input on TTY, missing credentials, `gai.InvalidParameterErr`, `gai.ErrMissingAPIKey`, `gai.UnsupportedInputModalityErr` |
| `3` | `ExitError` | `gai.ApiErr`, `*classifier.ResponseError`, network/timeout errors, unexpected provider payload shape |
| `4` | `ExitRefused` | Model returned `Answer.Refused == true` |

Threshold comparisons in `yes` and `ask` parse both `--threshold` and `PredicateAnswer.Probability` into `*big.Rat` so decimal boundaries are exact without `float64` rounding.

`formatError` renders `*gai.ApiErr` concisely (`<provider> API error (<status>): <message>`) without echoing request headers or credentials.

## Flag parsing and testability

Root flag parsing (`app.go`) runs with `pflag.SetInterspersed(false)` so common flags placed before the subcommand are captured into `CommonOpts`. Each subcommand then creates an interspersed `FlagSet` seeded from those values and appends any repeatable flags (`-H`, `--media`), so common flags work in any position.

`App` injects `Stdin`, `Stdout`, `Stderr`, `Getenv`, `IsTTY`, `ReadFile`, and `Resolve`. Unit tests swap `Resolve` to return a `classifier.Func` fake, exercising the full CLI pipeline offline with `go test -race ./...`.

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
2. Add JSON output struct(s) in `internal/cli/format.go` preserving `json.Number` fields.
3. Register the subcommand in `App.run` (`internal/cli/app.go`) and add its help text in `internal/cli/help.go`.
4. Add offline tests in `internal/cli/cli_test.go` using `newHarness` and update `internal/skills/data/core/` and `README.md`.
