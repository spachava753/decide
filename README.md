# decide

A Unix-friendly command-line interface for decision models (OpenAI Decisions, Cloudflare Clef & Clairic, TypeSafe System One / Jev, Perplexity Decisions, and OpenRouter) built on [`github.com/spachava753/gai/x/classifier`](https://github.com/spachava753/gai).

Decision models answer typed questions about an input in one forward pass and return calibrated probabilities, scores, and structured extractions instead of free-form text.

## Install

```sh
go install github.com/spachava753/decide@v0.1.0
```

Or from a local checkout:

```sh
go install ./...
```

## Quick start

Configure an API key in your environment:

```sh
# OpenAI Decisions (default model: gpt-6-luna)
export OPENAI_API_KEY=...

# Cloudflare Workers AI (defaults: @cf/cloudflare/clef and @cf/cloudflare/clairic)
export CLOUDFLARE_ACCOUNT_ID=...
export CLOUDFLARE_API_TOKEN=...

# TypeSafe System One (defaults: jev-1.13.0, jev-1.14.0 for box)
export TYPESAFE_API_KEY=...

# Perplexity Decisions (default: pplx-decider-v1.1-27b)
export PERPLEXITY_API_KEY=...

# OpenRouter (default: typesafe/jev-1.13; perplexity/* uses the Perplexity route)
export OPENROUTER_API_KEY=...
```

When `--provider` (or `DECIDE_PROVIDER`) is omitted, `decide` picks a configured provider automatically: Cloudflare for `extract`/`estimate`/`forecast`, TypeSafe for `box`, and otherwise the first configured provider in the order `openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter`.

## Commands

| Command | Question type | Plain stdout | Notes |
| --- | --- | --- | --- |
| `decide yes` | Predicate | `yes` or `no` (or `--prob`) | Exits `0` for yes, `1` for no at `--threshold` (default `0.5`) |
| `decide choose` | Choice | Selected option | `-o val[=desc]` or `--options a,b,c` |
| `decide score` | Score | Weighted score (`0..N-1`) | `-l lbl[=desc]` or `--levels low,med,high` |
| `decide extract` | Extraction (Clairic) | Extracted value (or lines for lists) | `--type text\|number\|date\|time\|datetime\|duration\|list` |
| `decide estimate` | Estimate (Clairic) | Estimated value | `--min` and `--max` (numbers or `YYYY-MM-DD`) |
| `decide forecast` | Forecast (Clairic) | One step value per line | `--min`, `--max`, `--horizon`, `--interval` |
| `decide box` | Box (TypeSafe Jev 1.14+) | `top bottom left right` | Requires `--media <image>` |
| `decide ask` | Multiple questions | `name<TAB>value` per line | Single request from JSON spec or inline flags |

All commands accept `--json` (`-j`) for structured JSON output (or NDJSON in stream mode) including probabilities, confidence, model name, and usage counts. Errors and diagnostics are written to stderr only.

## Pipeline examples

### Use `yes` as a shell condition

```sh
if cat email.txt | decide yes -q "Is this a newsletter?"; then
  mv email.txt archive/newsletters/
fi
```

Adjust the threshold and inspect the raw probability:

```sh
cat alert.txt | decide yes -t 0.85 --prob "Does this describe a production outage?"
```

### Route tickets with `choose` and `case`

```sh
team=$(cat ticket.txt | decide choose "Which team should handle this ticket?" \
  -o "billing=Invoices, charges, and refunds" \
  -o "technical=Bugs, outages, and API errors" \
  -o "sales=Pricing, plans, and demos")

case "$team" in
  billing)   ./route.sh billing < ticket.txt ;;
  technical) ./route.sh eng < ticket.txt ;;
  sales)     ./route.sh sales < ticket.txt ;;
esac
```

### Rate items on an ordered scale with `score`

```sh
cat review.txt | decide score "How satisfied is the customer?" \
  --levels frustrated,neutral,delighted --json | jq '{score, levels}'
```

### Answer multiple questions in one request with `ask`

Using inline flags:

```sh
cat ticket.txt | decide ask \
  --yes "refund:Does the customer request a refund?" \
  --choose "team:billing,technical,sales:Which team owns this?" \
  --score "urgency:low,medium,high:How urgent is this?" \
  --json | jq '.answers'
```

Or from a JSON spec (`questions.json`):

```json
[
  {
    "name": "refund",
    "instructions": "Does the customer request a refund?",
    "predicate": {}
  },
  {
    "name": "team",
    "instructions": "Which team handles this?",
    "choice": {
      "options": [
        {"value": "billing", "description": "Invoices and duplicate charges"},
        {"value": "technical", "description": "Bugs and outages"},
        {"value": "sales", "description": "Pricing and trials"}
      ]
    }
  }
]
```

```sh
cat ticket.txt | decide ask -Q questions.json --json
```

### Filter a stream of lines or NDJSON records

Keep only matching lines (like `grep`):

```sh
cat messages.txt | decide yes --lines --filter -c 4 "Is this an action item?"
```

Filter an NDJSON stream by a nested field and pass matching records to `jq`:

```sh
cat tickets.ndjson \
  | decide yes --ndjson --field body --filter -c 4 "Does the customer request a refund?" \
  | jq -r '.id'
```

Classify every line and emit NDJSON with probabilities:

```sh
cat subjects.txt \
  | decide choose --lines --json --include-input -c 4 "Categorize email" \
    --options newsletter,receipt,personal,alert \
  | jq -c 'select(.answer == "alert")'
```

Use with `xargs`:

```sh
find emails/ -name '*.txt' -print0 | xargs -0 -I{} sh -c '
  if decide yes -q -f "$1" "Requires a reply today?"; then
    printf "%s\n" "$1"
  fi
' _ {}
```

### Extract structured values and estimates (Cloudflare Clairic)

```sh
echo "Invoice issued October 20, 2026, net 30, total \$1,240.50." \
  | decide extract -p cloudflare --type date "Invoice due date"

echo "Invoice issued October 20, 2026, net 30, reliable repeat buyer." \
  | decide estimate -p cloudflare --min 0 --max 120 --step 1 "Days until payment" --json \
  | jq '{value, p10, p90}'
```

### Classify images or multimodal attachments

```sh
decide yes --media receipt.png "Is this a food receipt?"
decide box -p typesafe --media kitchen.png "Locate the coffee mug"
```

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success (for `yes`: true / probability >= threshold) |
| `1` | For `yes`: false / probability < threshold |
| `2` | Usage, flag, configuration, or request validation error |
| `3` | Provider API, network, timeout, or response decoding error |
| `4` | Model refused to answer |

## Environment variables

| Variable | Purpose |
| --- | --- |
| `DECIDE_PROVIDER` | Default provider (`openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter`) |
| `DECIDE_MODEL` | Default model name |
| `DECIDE_BASE_URL` | Override provider API base URL |
| `DECIDE_TIMEOUT` | Default per-request timeout (default `30s`) |
| `DECIDE_SAFETY_ID` | Default OpenAI `safety_identifier` |
| `OPENAI_API_KEY` | OpenAI Decisions API key |
| `CLOUDFLARE_ACCOUNT_ID` | Cloudflare account ID |
| `CLOUDFLARE_API_TOKEN` | Cloudflare Workers AI token |
| `TYPESAFE_API_KEY` | TypeSafe System One API key |
| `PERPLEXITY_API_KEY` | Perplexity Decisions API key |
| `OPENROUTER_API_KEY` | OpenRouter API key |

Run `decide --help` or `decide <command> --help` for full flag documentation.
