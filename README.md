# decide

Command-line tool for decision models (OpenAI Decisions, Cloudflare Clef & Clairic, TypeSafe System One/Jev, Perplexity Decisions, Liquid AI d1, OpenRouter). Decision models answer typed questions about an input in one forward pass and return calibrated probabilities, scores, and extractions instead of generated text.

## Install

```sh
go install github.com/spachava753/decide@latest
```

Or from a local checkout:

```sh
make install
```

## Quick start

Export an API key (for example `OPENAI_API_KEY`, or `CLOUDFLARE_ACCOUNT_ID` + `CLOUDFLARE_API_TOKEN`), or set up [named model entries](#config-file-and-model-entries), and pipe input into `decide`:

```sh
# 1. Gate a shell branch with yes/no exit codes (0 = yes, 1 = no)
if cat email.txt | decide yes -q "Is this a newsletter?"; then
  mv email.txt newsletters/
fi

# 2. Route an item into categories
team=$(cat ticket.txt | decide choose "Which team owns this?" \
  -o "billing=Invoices and refunds" \
  -o "technical=Bugs and outages" \
  -o "sales=Pricing and demos")

# 3. Answer multiple questions in a single request and read with jq
cat ticket.txt | decide ask \
  --yes "refund:Does the customer request a refund?" \
  --choose "team:billing,technical,sales:Owning team?" \
  --score "urgency:low,medium,high:Urgency?" \
  --json | jq '{refund: .answers.refund.probability, team: .answers.team.answer, urgency: .answers.urgency.score}'

# 4. Filter an NDJSON stream by a nested field (like grep for semantics)
cat tickets.ndjson \
  | decide yes --ndjson --field body --filter -c 4 "Requests a refund?" \
  | jq -r '.id'

# 5. Extract structured values or grid estimates (Cloudflare Clairic or Liquid)
echo "Invoice issued Oct 20, 2026, net 30." \
  | decide extract --type date "Invoice due date"

# 6. Find personal data, tag every topic that applies, count objects (Liquid)
cat note.txt | decide -u liquid spans "Personal data: names, emails, phone numbers"
cat article.txt | decide -u liquid choose --multi "Topics?" --options politics,sports,business
decide -u liquid box --all --count --media crowd.jpg "People"
```

## Commands at a glance

| Command | Question type | Default stdout |
| --- | --- | --- |
| `decide yes <question>` | Yes/no predicate | `yes` / `no` (or `--prob`); exits `0` / `1` at `--threshold` |
| `decide choose [question]` | Multi-class choice (`-o` / `--options`); `--multi` for every option that applies | Selected option (one per line with `--multi`) |
| `decide score [question]` | Ordered scale (`-l` / `--levels`, `0..N-1`) | Weighted numeric score |
| `decide extract [instructions]` | Typed extraction (`--type text\|number\|date\|...`) | Extracted value |
| `decide estimate [instructions]` | Bounded numeric/date grid (`--min`, `--max`) | Estimated value |
| `decide forecast [instructions]` | Multi-step grid forecast (`--horizon`, `--interval`) | One step value per line |
| `decide box --media <img> <instructions>` | Image bounding box; `--all` for every instance, `--count` for how many | `top bottom left right` per box |
| `decide spans <instructions>` | Matching passages (PII, quotes, clauses) | `start<TAB>end<TAB>text` per match |
| `decide ask` | Multiple questions in one call (`-Q`, `--yes`, `--choose`, `--score`, `--multi`, `--spans`) | `name<TAB>value` per line |
| `decide models` | Configured model entries and what each can do (`--known` for the built-in matrix) | Table |
| `decide skills` | Embedded agent skill docs (`list`, `get core`) | Markdown guide |

Add `-j`/`--json` for full probabilities, confidence, model, and usage (NDJSON in `--lines`/`--ndjson` stream mode). Run `decide --help` or `decide <command> --help` for all flags.

## Config file and model entries

Named model entries live in `$XDG_CONFIG_HOME/decide/config.toml` (or `~/.config/decide/config.toml`; override with `--config` or `DECIDE_CONFIG`). Each entry names a provider, an optional model and base URL, and a shell command whose standard output is the API key. The file never holds the key, and `decide` doesn't depend on any secret store: the command can read an environment variable, a `.env` file, 1Password, `pass`, a keychain, or an HTTP endpoint. Fields that would hold a literal key (`api_key`, `account_id`) are rejected.

```toml
default = "jev"
command_timeout = "30s"      # limit for each credential command (default 30s)

[defaults]                   # optional: entry per question kind
extraction = "clairic"
spans = "liquid"

[models.jev]
provider = "openrouter"
model = "typesafe/jev-1.13"
api_key_command = "op read 'op://Private/OpenRouter/credential'"   # 1Password

[models.clef]
provider = "cloudflare"
model = "@cf/cloudflare/clef"
api_key_command = "printenv CLOUDFLARE_API_TOKEN"                 # environment variable
account_id_command = "printenv CLOUDFLARE_ACCOUNT_ID"

[models.clairic]
provider = "cloudflare"
model = "@cf/cloudflare/clairic"                                   # no command: CLOUDFLARE_* variables

[models.liquid]
provider = "liquid"
model = "d1.2"
api_key_command = "sed -n 's/^LIQUID_API_KEY=//p' ~/.config/decide/.env"   # .env file

[models.pplx]
provider = "perplexity"
model = "pplx-decider-v1.3"
api_key_command = "curl -fsS https://vault.example/v1/perplexity-key"     # HTTP fetch
```

`decide` runs each command with `sh -c`, uses its standard output with surrounding whitespace trimmed, and treats empty output, a non-zero exit, or a timeout as an error that names the entry and field and shows the command's stderr (never its stdout). Commands run only for the selected entry, only after the capability check below passes, and at most once per invocation, even in batch mode. An entry without a command reads the provider's usual environment variable.

Pick an entry per call with `-u`/`--use` (or `DECIDE_USE`). Without it, `decide` uses the `[defaults]` entry for the question kind, then `default`. `-p`/`--provider` and `DECIDE_PROVIDER` still work as before and bypass the config. `decide models` shows each entry and the question kinds its model can do. The full format is in `decide skills get core --ref config`.

Before any network call or credential command, `decide` checks the chosen model against its capability matrix and exits `2` with a message such as `model entry "jev" (openrouter system-one typesafe/jev-1.13) can't do spans questions ... configured entries that can: liquid`. When a provider itself rejects a model (HTTP 400/404/422), the error names the model.

## Providers and environment variables

Without a config entry, `-p`/`--provider`, or `DECIDE_PROVIDER`, `decide` picks the first provider in table order whose API keys are set and whose default model can do every question in the request. So `extract`/`estimate`/`forecast` go to Cloudflare Clairic, then Liquid; `box` to TypeSafe, then Liquid; `box --all` and `choose --multi` to Liquid; `spans` to Perplexity v1.3, then Liquid.

| Provider | Environment variables | Default model | Can also do |
| --- | --- | --- | --- |
| `openai` | `OPENAI_API_KEY` | `gpt-6-luna` | |
| `cloudflare` | `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | `@cf/cloudflare/clef` (`@cf/cloudflare/clairic` for extract/estimate/forecast) | extract, estimate, forecast (Clairic) |
| `typesafe` | `TYPESAFE_API_KEY` | `jev-1.13.0` (`jev-1.14.0` for `box`) | box (1.14) |
| `perplexity` | `PERPLEXITY_API_KEY` | `pplx-decider-v1.1-27b` (`pplx-decider-v1.3` for `spans`) | spans (v1.3) |
| `openrouter` | `OPENROUTER_API_KEY` | `typesafe/jev-1.13` (`perplexity/*` and `liquid/*` use the Decisions route) | |
| `liquid` | `LIQUID_API_KEY` | `d1.2` | multi-choice, box, boxes, spans, extract (text/number/date), estimate (numeric) |

Every provider answers `yes`, `choose`, and `score` (Clairic excepted). `decide models --known` prints the full matrix.

Clairic stays the first choice for `extract` and `estimate` because it supports every extraction type and estimate option and also forecasts; Liquid supports a subset, so it is used when it is the only one configured or when a single `ask` call mixes these with yes/choose/score questions (which Clairic can't). Set `[defaults] extraction = "liquid"` to prefer Liquid.

Optional defaults: `DECIDE_PROVIDER`, `DECIDE_MODEL`, `DECIDE_BASE_URL` (these three apply only when no entry is selected), `DECIDE_TIMEOUT` (default `30s`), `DECIDE_SAFETY_ID`.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success (`yes`: probability >= threshold) |
| `1` | `yes`: probability < threshold; `box`/`spans`: nothing found |
| `2` | Usage, flag, configuration, or validation error, including a model that can't do the question kind |
| `3` | Provider API, network, timeout, or response decode error |
| `4` | Model refused to answer |

## Agent skill

`decide` ships a discovery skill stub at [skills/decide/SKILL.md](skills/decide/SKILL.md) and serves the full version-matched guide from the binary:

```sh
npx skills add spachava753/decide   # or a local checkout path
decide skills get core              # full guide; add --ref commands|providers|config|pipelines or --full
```

For architecture and contributor details, see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
