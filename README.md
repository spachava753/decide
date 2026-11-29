# decide

Command-line tool for decision models (OpenAI Decisions, Cloudflare Clef & Clairic, TypeSafe System One/Jev, Perplexity Decisions, OpenRouter). Decision models answer typed questions about an input in one forward pass and return calibrated probabilities, scores, and extractions instead of generated text.

## Install

```sh
go install github.com/spachava753/decide@latest
```

Or from a local checkout:

```sh
make install
```

## Quick start

Export an API key (for example `OPENAI_API_KEY`, or `CLOUDFLARE_ACCOUNT_ID` + `CLOUDFLARE_API_TOKEN`) and pipe input into `decide`:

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

# 5. Extract structured values or grid estimates (Cloudflare Clairic)
echo "Invoice issued Oct 20, 2026, net 30." \
  | decide extract --type date "Invoice due date"
```

## Commands at a glance

| Command | Question type | Default stdout |
| --- | --- | --- |
| `decide yes <question>` | Yes/no predicate | `yes` / `no` (or `--prob`); exits `0` / `1` at `--threshold` |
| `decide choose [question]` | Multi-class choice (`-o` / `--options`) | Selected option |
| `decide score [question]` | Ordered scale (`-l` / `--levels`, `0..N-1`) | Weighted numeric score |
| `decide extract [instructions]` | Typed extraction (`--type text\|number\|date\|...`) | Extracted value |
| `decide estimate [instructions]` | Bounded numeric/date grid (`--min`, `--max`) | Estimated value |
| `decide forecast [instructions]` | Multi-step grid forecast (`--horizon`, `--interval`) | One step value per line |
| `decide box --media <img> <instructions>` | Image bounding box | `top bottom left right` |
| `decide ask` | Multiple questions in one call (`-Q`, `--yes`, `--choose`, `--score`) | `name<TAB>value` per line |
| `decide skills` | Embedded agent skill docs (`list`, `get core`) | Markdown guide |

Add `-j`/`--json` for full probabilities, confidence, model, and usage (NDJSON in `--lines`/`--ndjson` stream mode). Run `decide --help` or `decide <command> --help` for all flags.

## Providers and environment variables

When `-p`/`--provider` and `DECIDE_PROVIDER` are omitted, `decide` auto-detects from configured environment variables (`cloudflare` for `extract`/`estimate`/`forecast`, `typesafe` for `box`, otherwise first configured in table order):

| Provider | Environment variables | Default model |
| --- | --- | --- |
| `openai` | `OPENAI_API_KEY` | `gpt-6-luna` |
| `cloudflare` | `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | `@cf/cloudflare/clef` (`@cf/cloudflare/clairic` for Clairic commands) |
| `typesafe` | `TYPESAFE_API_KEY` | `jev-1.13.0` (`jev-1.14.0` for `box`) |
| `perplexity` | `PERPLEXITY_API_KEY` | `pplx-decider-v1.1-27b` |
| `openrouter` | `OPENROUTER_API_KEY` | `typesafe/jev-1.13` (`perplexity/*` uses Perplexity route) |

Optional defaults: `DECIDE_PROVIDER`, `DECIDE_MODEL`, `DECIDE_BASE_URL`, `DECIDE_TIMEOUT` (default `30s`), `DECIDE_SAFETY_ID`.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success (`yes`: probability >= threshold) |
| `1` | `yes`: probability < threshold |
| `2` | Usage, flag, configuration, or validation error |
| `3` | Provider API, network, timeout, or response decode error |
| `4` | Model refused to answer |

## Agent skill

`decide` ships a discovery skill stub at [skills/decide/SKILL.md](skills/decide/SKILL.md) and serves the full version-matched guide from the binary:

```sh
npx skills add spachava753/decide   # or a local checkout path
decide skills get core              # full guide; add --ref commands|providers|pipelines or --full
```

For architecture and contributor details, see [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
