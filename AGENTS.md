# decide

Go CLI for decision models built on `github.com/spachava753/gai/x/classifier`. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for architecture, data flow, and how to add subcommands.

## Commands

```sh
make check          # gofmt check, go vet ./..., go test -race -count=1 ./...
make build          # build ./decide with ldflags version injection
make install        # go install with ldflags version injection
make vet            # go vet ./...
make test           # go test -race -count=1 ./...
```

Override version explicitly when needed: `make build VERSION=v0.1.0`.

## Layout

- `main.go` — OS signal handling and process exit entry point
- `internal/provider/` — provider auto-detection, model defaults, env lookup, and `gai/x/classifier` constructors
- `internal/cli/` — flag parsing, input/stream readers, ordered batch worker pool, subcommands (`yes`, `choose`, `score`, `extract`, `estimate`, `forecast`, `box`, `ask`, `skills`), formatters, and offline tests
- `internal/skills/` — embedded agent skill guides (`//go:embed all:data`) served by `decide skills`
- `skills/decide/SKILL.md` — minimal discovery stub for `npx skills add`
- `docs/ARCHITECTURE.md` — package overview, data flow, error/exit-code model, and extension guide

## Conventions and rules

- **No HTTP clients here**: every API call must go through `github.com/spachava753/gai/x/classifier`.
- **No live API calls in `go test`**: unit tests must stay completely offline using a fake `classifier.Classifier` injected via `App.Resolve`.
- **Keep skills in sync**: when changing commands, flags, providers, or exit codes, update `internal/skills/data/core/` alongside `--help` and `README.md`. Leave `skills/decide/SKILL.md` as a small discovery stub.
- **Secrets**: read API keys from environment variables only (never flags), never print or log keys/tokens/account IDs, and never commit live response captures containing account metadata.
- **Manual live smoke checks** (optional, using gitignored `live.op.env`):

```sh
op-agent run --env-file live.op.env -- decide -p openai yes "Is this a greeting?" -i "Hello there!"
op-agent run --env-file live.op.env -- decide -p cloudflare yes "Is this a greeting?" -i "Hello there!"
```
