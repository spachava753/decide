# Reference: Config File and Model Entries

`decide` reads named model entries from a TOML config file. Each entry names a provider, an optional model and base URL, and a shell command that prints its API key. The file never holds the secret itself, and `decide` doesn't depend on any particular secret store: the command can read an environment variable, a `.env` file, 1Password, `pass`, a keychain, or an HTTP endpoint.

## Location

1. `--config <path>` (must exist)
2. `DECIDE_CONFIG` (must exist)
3. `$XDG_CONFIG_HOME/decide/config.toml`, else `~/.config/decide/config.toml` (`%AppData%\decide\config.toml` on Windows). A missing file here is fine: `decide` falls back to environment auto-detection.

## Format

```toml
# Entry used when --use is omitted.
default = "jev"

# Limit for each credential command (Go duration; default "30s").
command_timeout = "30s"

# Optional: entry per question kind when --use is omitted. Overrides `default`.
# Kinds: predicate, choice, multi_choice, score, box, boxes, spans, extraction, estimate, forecast.
[defaults]
extraction = "clairic"
estimate = "clairic"
forecast = "clairic"
multi_choice = "liquid"
boxes = "liquid"
spans = "liquid"

[models.jev]
provider = "openrouter"            # openai, cloudflare, typesafe, perplexity, openrouter, liquid
model = "typesafe/jev-1.13"        # optional; default depends on provider and question kind
api_key_command = "op read 'op://Private/OpenRouter/credential'"   # 1Password

[models.clef]
provider = "cloudflare"
model = "@cf/cloudflare/clef"
api_key_command = "printenv CLOUDFLARE_API_TOKEN"                   # an environment variable
account_id_command = "printenv CLOUDFLARE_ACCOUNT_ID"

[models.clairic]
provider = "cloudflare"
model = "@cf/cloudflare/clairic"   # no commands: CLOUDFLARE_API_TOKEN and CLOUDFLARE_ACCOUNT_ID

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key_command = "sed -n 's/^LIQUID_API_KEY=//p' ~/.config/decide/.env"   # a .env file

[models.pplx]
provider = "perplexity"
model = "pplx-decider-v1.3"
api_key_command = "curl -fsS -H \"Authorization: Bearer $VAULT_TOKEN\" https://vault.example/v1/perplexity"   # HTTP

[models.pplx-or]
provider = "openrouter"
model = "perplexity/pplx-decider-v1.2"
api = "decisions"                  # openrouter only: "system-one" or "decisions"
api_key_command = "pass show openrouter"
```

Fields per entry:

| Field | Required | Meaning |
| --- | --- | --- |
| `provider` | yes | `openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter`, or `liquid` |
| `model` | no | Model name; omitted means the provider default for the question kind (same defaults as `-p`) |
| `base_url` | no | Custom API base URL including its prefix (e.g. `/v1`) |
| `api_key_command` | no | Shell command that prints the API key; omitted means the provider's usual variable (`OPENAI_API_KEY`, `LIQUID_API_KEY`, ...) |
| `account_id_command` | no | Cloudflare only: shell command that prints the account ID; omitted means `CLOUDFLARE_ACCOUNT_ID` |
| `api` | no | OpenRouter only: `system-one` (`/api/v1`) or `decisions` (`/api/alpha`); omitted means `decisions` for `perplexity/` and `liquid/` models, `system-one` otherwise |

## Credential commands

- `decide` runs the command with `sh -c '<command>'` (POSIX `sh`, so quoting, pipes, `$VAR` expansion, and `~` work), in decide's working directory and environment. Its stdin is `/dev/null`: decide's own stdin is the classifier input.
- The secret is the command's standard output with surrounding whitespace trimmed. Empty output is an error.
- A non-zero exit is an error that names the entry and field and shows the command's stderr (up to 500 bytes), e.g. `model entry "jev": api_key_command exited with status 1: [ERROR] not signed in`. It never shows stdout or the command text, because either may contain the secret.
- Each command has a timeout (`command_timeout`, default `30s`); on timeout its whole process group is killed. Raise the timeout if your secret store prompts for unlock.
- Commands run lazily: only for the entry actually selected, only after the capability check passes, and at most once per invocation, even with `--lines`/`--ndjson` and `-c`.
- Setting `api_key`, `account_id`, `token`, or `api_token` in an entry is rejected so a pasted key can't end up in the file. Unknown keys are errors, so typos fail loudly.
- Without a command, an entry reads the same environment variable `-p` would (`OPENAI_API_KEY`, `CLOUDFLARE_API_TOKEN`, ...), so the common case needs no boilerplate.
- Entry names may contain letters, digits, `.`, `_`, and `-`.

## Choosing a model per call

Precedence, highest first:

1. `-u, --use <entry>`
2. `-p, --provider <name>`: the environment-variable path, ignoring the config (as before config files existed). `--use` and `--provider` together are an error.
3. `DECIDE_USE`
4. `DECIDE_PROVIDER`
5. The config's `[defaults]` entry for the question kinds, then `default`. If the questions in one `ask` call map to different `[defaults]` entries, `decide` exits `2` and asks for `--use`.
6. Environment auto-detection (first provider with API keys whose default model can do every question kind).

`-m/--model` and `--base-url` override the selected entry's fields. `DECIDE_MODEL` and `DECIDE_BASE_URL` apply only when no entry is selected.

## Capability check

Before running credential commands or sending anything, `decide` checks the chosen provider route and model against its built-in capability matrix (`decide models --known`) and exits `2` with a message such as:

```text
decide: model entry "jev" (openrouter system-one typesafe/jev-1.13) can't do spans questions (question "spans"); ... known models that can: perplexity pplx-decider-v1.3, ..., liquid d1.2, ...; configured entries that can: liquid (pass --use)
```

Models not in the matrix are sent as-is; the provider decides. When a provider rejects a request with HTTP 400, 404, or 422 (how providers report a model that can't answer a question kind), the error names the model: `model entry "liquid" (liquid d1) rejected the request: liquid API error (422): ...` (exit `3`). Option-level gaps that `gai` detects before sending, such as `--integer` on Liquid, exit `2`: `liquid can't do Extraction.Integer (question "value")`.

`decide models` lists configured entries, the default, and what each can do (`kind?` = not in the matrix). It runs no credential commands, prints no command text, and makes no network calls; `--json` reports `api_key_from` as `api_key_command` or the environment variable used.
