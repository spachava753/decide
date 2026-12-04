# Reference: Config File and Model Entries

`decide` reads named model entries from a TOML config file. Each entry names a provider, an optional model and base URL, and where to find its API key. The file holds references to credentials, never the credentials themselves.

## Location

1. `--config <path>` (must exist)
2. `DECIDE_CONFIG` (must exist)
3. `$XDG_CONFIG_HOME/decide/config.toml`, else `~/.config/decide/config.toml` (`%AppData%\decide\config.toml` on Windows). A missing file here is fine: `decide` falls back to environment auto-detection.

## Format

```toml
# Entry used when --use is omitted.
default = "jev"

# 1Password CLI used for op:// references (default "op"; DECIDE_OP_COMMAND overrides).
op_command = "op"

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
api_key = "op://Private/OpenRouter/credential"

[models.clef]
provider = "cloudflare"
model = "@cf/cloudflare/clef"
api_key = "env:CLOUDFLARE_API_TOKEN"
account_id = "env:CLOUDFLARE_ACCOUNT_ID"   # env:NAME, op://..., or the literal ID

[models.clairic]
provider = "cloudflare"
model = "@cf/cloudflare/clairic"           # api_key/account_id default to the CLOUDFLARE_* variables

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key = "env:LIQUID_API_KEY"

[models.pplx-or]
provider = "openrouter"
model = "perplexity/pplx-decider-v1.2"
api = "decisions"                          # openrouter only: "system-one" or "decisions"
```

Fields per entry:

| Field | Required | Meaning |
| --- | --- | --- |
| `provider` | yes | `openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter`, or `liquid` |
| `model` | no | Model name; omitted means the provider default for the question kind (same defaults as `-p`) |
| `base_url` | no | Custom API base URL including its prefix (e.g. `/v1`) |
| `api_key` | no | `env:NAME` or `op://vault/item/field`; omitted means the provider's usual variable (`OPENAI_API_KEY`, `LIQUID_API_KEY`, ...) |
| `account_id` | no | Cloudflare only: `env:NAME`, `op://...`, or the literal account ID; omitted means `CLOUDFLARE_ACCOUNT_ID` |
| `api` | no | OpenRouter only: `system-one` (`/api/v1`) or `decisions` (`/api/alpha`); omitted means `decisions` for `perplexity/` and `liquid/` models, `system-one` otherwise |

Rules:

- Literal API keys are rejected. Unknown keys are errors, so typos fail loudly.
- `op://` references run `<op_command> read --no-newline <ref>` only when that entry is used, after the capability check passes and before the request is sent. Use a 1Password service account (for example a wrapper like `op-agent`) for unattended runs.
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

Before resolving credentials or sending anything, `decide` checks the chosen provider route and model against its built-in capability matrix (`decide models --known`) and exits `2` with a message such as:

```text
decide: model entry "jev" (openrouter system-one typesafe/jev-1.13) can't do spans questions (question "spans"); ... known models that can: perplexity pplx-decider-v1.3, ..., liquid d1.2, ...; configured entries that can: liquid (pass --use)
```

Models not in the matrix are sent as-is; the provider decides. When a provider rejects a request with HTTP 400, 404, or 422 (how providers report a model that can't answer a question kind), the error names the model: `model entry "liquid" (liquid d1) rejected the request: liquid API error (422): ...` (exit `3`). Option-level gaps that `gai` detects before sending, such as `--integer` on Liquid, exit `2`: `liquid can't do Extraction.Integer (question "value")`.

`decide models` lists configured entries, the default, and what each can do (`kind?` = not in the matrix). It reads no secrets and makes no network calls.
