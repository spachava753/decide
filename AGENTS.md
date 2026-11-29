# decide

Go CLI for decision models built on `github.com/spachava753/gai/x/classifier`.

## Build and checks

```sh
go vet ./...
go test -race ./...
go build .
go install ./...
```

## Layout

- `main.go` — thin entry point handling OS signals and process exit codes
- `internal/provider/` — provider auto-detection, model defaults, environment lookup, and `gai/x/classifier` client constructors
- `internal/cli/` — flag parsing, input/stream readers, ordered concurrent batch runner, subcommands (`yes`, `choose`, `score`, `extract`, `estimate`, `forecast`, `box`, `ask`), output formatting, and offline unit tests

## Testing conventions

- Unit tests must stay completely offline using a fake `classifier.Classifier` (via `App.Resolve`). Never make network calls in `go test`.
- For manual live smoke checks against OpenAI Decisions and Cloudflare Workers AI, use the gitignored `live.op.env` file via `op-agent`:

```sh
op-agent run --env-file live.op.env -- decide -p openai yes "Is this a greeting?" -i "Hello there!"
op-agent run --env-file live.op.env -- decide -p cloudflare yes "Is this a greeting?" -i "Hello there!"
```

- Never print or log API keys, tokens, or account IDs, and do not commit live response captures containing account metadata.
