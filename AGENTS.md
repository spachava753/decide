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
- `internal/config/` — TOML config file of named model entries and credential commands
- `internal/provider/` — capability matrix (`capabilities.go`), model selection and defaults, credential commands and env fallbacks, and `gai/x/classifier` constructors
- `internal/cli/` — flag parsing, model-entry selection (`select.go`), input/stream readers, ordered batch worker pool, subcommands (`yes`, `choose`, `score`, `extract`, `estimate`, `forecast`, `box`, `spans`, `ask`, `models`, `skills`), formatters, and offline tests
- `internal/skills/` — embedded agent skill guides (`//go:embed all:data`) served by `decide skills`
- `skills/decide/SKILL.md` — minimal discovery stub for `npx skills add`
- `docs/ARCHITECTURE.md` — package overview, data flow, error/exit-code model, and extension guide

## Conventions and rules

- **No HTTP clients here**: every API call must go through `github.com/spachava753/gai/x/classifier`.
- **No live API calls in `go test`**: unit tests must stay completely offline using a fake `classifier.Classifier` injected via `App.Resolve`.
- **Keep skills in sync**: when changing commands, flags, providers, config format, or exit codes, update `internal/skills/data/core/` alongside `--help` and `README.md`. Leave `skills/decide/SKILL.md` as a small discovery stub.
- **Keep the capability matrix in sync** with gai's `x/classifier/design.md#capability-matrix` when gai adds models or question kinds (`internal/provider/capabilities.go` and `references/providers.md`).
- **Secrets**: API keys come from environment variables or a config entry's credential command (`api_key_command`, `account_id_command`, run with `sh -c`); never flags, never literal values in the config file, and no built-in dependency on any secret store. Never print or log keys/tokens/account IDs or credential command text, and never commit live response captures containing account metadata. Tests fake `App.RunCommand`, except the runner tests in `internal/cli/command_test.go`, which run harmless local commands.
- **Manual live smoke checks** (optional; a dev convenience, not a product dependency: gitignored `live.op.env` holds 1Password references for `OPENAI_API_KEY`, `CLOUDFLARE_*`, `OPENROUTER_API_KEY`, `TYPESAFE_API_KEY`, and `LIQUID_API_KEY`). `op-agent run` fails if any referenced item is missing, so drop a line from a copy of the file if needed. Pass `</dev/null` or `-i` when stdin is an open pipe.

```sh
op-agent run --env-file live.op.env -- decide -p openai yes "Is this a greeting?" -i "Hello there!"
op-agent run --env-file live.op.env -- decide -p cloudflare yes "Is this a greeting?" -i "Hello there!"
op-agent run --env-file live.op.env -- decide -p liquid spans "Names" -i "Ada wrote to Bob"
op-agent run --env-file live.op.env -- decide -p typesafe box --media image.png "the red circle" </dev/null
# Config entries can fetch keys themselves, e.g. api_key_command = "op-agent read 'op://Agent Secrets/OpenRouter/API Key'".
decide --config /path/to/test-config.toml models
```
