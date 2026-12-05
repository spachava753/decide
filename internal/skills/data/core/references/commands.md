# Reference: Commands, Flags, and JSON Schemas

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success (for single-item `yes`: probability >= `--threshold`) |
| `1` | Single-item `yes`: probability < `--threshold`; single-item `box`/`spans`: nothing found |
| `2` | Usage, flag, configuration, missing input, or request validation error, including a model that can't do the question kind (checked before any network call) |
| `3` | Provider API, network, timeout, or response decoding error |
| `4` | Model refused to answer |

## Common flags (accepted before or after subcommand)

- `-u, --use <entry>`: Model entry from the config file (`DECIDE_USE`; see `--ref config`)
- `--config <path>`: Config file (`DECIDE_CONFIG`; default `$XDG_CONFIG_HOME/decide/config.toml`)
- `-p, --provider <name>`: `openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter`, `liquid`, using environment API keys and ignoring the config (`DECIDE_PROVIDER`)
- `-m, --model <name>`: Model override; overrides the entry's model (`DECIDE_MODEL` applies only without an entry)
- `--base-url <url>`: Custom API base URL (`DECIDE_BASE_URL` applies only without an entry)
- `--timeout <dur>`: Per-request timeout (`DECIDE_TIMEOUT`, default `30s`)
- `--safety-id <id>`: OpenAI `safety_identifier` (`DECIDE_SAFETY_ID`)
- `-H, --header 'Name: Value'`: Extra HTTP header (repeatable)
- `-i, --input <text>`: Inline text input
- `-f, --file <path>`: Read input from file (`-` for stdin)
- `--json-input`: Parse input as JSON string, object, or array
- `--media <path>`: Attach image, audio, or video file (repeatable)
- `--lines`: Stream mode, one request per line
- `--ndjson`: Stream mode, one request per JSON line
- `--field <dot.path>`: Extract nested field from each `--ndjson` object
- `--include-input`: Echo input record in batch `--json` output
- `-c, --concurrency <n>`: Max concurrent requests in batch mode (preserves order; default `1`)
- `--continue-on-error`: Continue batch on item errors, emitting error records/diagnostics
- `-j, --json`: Emit JSON (NDJSON in batch mode)

## Subcommand flags and JSON outputs

### `decide yes [flags] <question>`
Flags: `-t/--threshold <num>` (default `0.5`), `--true <text>`, `--false <text>`, `-q/--quiet`, `--prob`, `--filter` (batch only).

JSON output:
```json
{"answer":"yes","yes":true,"probability":0.98,"threshold":0.5,"confidence":0.95,"model":"gpt-6-luna","usage":{"input_tokens":32,"output_tokens":0}}
```

### `decide choose [flags] [question]`
Flags: `-o/--option <val[=desc]>` (repeatable), `--options <a,b,c>`, `--multi`. At least 2 distinct options required.

JSON output:
```json
{"answer":"billing","probabilities":[{"value":"billing","probability":0.91},{"value":"support","probability":0.09}],"confidence":0.89,"model":"gpt-6-luna"}
```

With `--multi` (Liquid `d1.2` family), each option is judged separately; zero, one, or several can apply. Plain output prints one selected value per line (tab-separated per item in batch mode); exit `0` even when none apply. Probabilities are per option and need not sum to 1:
```json
{"answers":["sports","business"],"probabilities":[{"value":"politics","probability":0.04},{"value":"sports","probability":0.93},{"value":"business","probability":0.71}],"model":"d1.2"}
```

### `decide score [flags] [question]`
Flags: `-l/--level <lbl[=desc]>` (repeatable), `--levels <a,b,c>`. Levels are indexed `0..N-1` from lowest to highest; the score is their probability-weighted average.

JSON output:
```json
{"score":1.73,"levels":[{"index":0,"label":"low","probability":0.05},{"index":1,"label":"medium","probability":0.17},{"index":2,"label":"high","probability":0.78}],"model":"gpt-6-luna"}
```

### `decide extract [flags] [instructions]`
Flags: `--name` (default `value`), `-T/--type` (`text`, `number`, `date`, `time`, `datetime`, `duration`, `list`; default `text`), `--items` (`text`, `number`, `date` for lists), `--unit`, `--integer`, `--decimals <0-6>`, `--null-threshold <(0,1]>`.

JSON output: `{"value":..., "guess":..., "null_probability":..., "span":[start,end], "spans":[...], "text":..., "unit":..., "found":..., "path":..., "confidence":..., "model":..., "usage":...}`. Explicit absence sets `"value": null`. Liquid reports `text` (the value as written), `unit` (the unit it read, e.g. `EUR`), `found` (probability the value is present), and `path` (JSON Pointer for `--json-input`). Liquid supports `--type text|number|date` and `--unit` only.

### `decide estimate [flags] [instructions]`
Flags: `--name` (default `estimate`), `--min <num|YYYY-MM-DD>` (required), `--max <num|YYYY-MM-DD>` (required), `--step <num|month|year>`, `--scale <linear|log>`, `--null-threshold <(0,1]>`.

JSON output: `{"value":..., "mean":..., "median":..., "p10":..., "p90":..., "below_probability":..., "above_probability":..., "null_probability":..., "quantiles":[...], "confidence":..., "model":..., "usage":...}`. Liquid supports numeric bounds and `--step` only, and reports the median as `value` with a `p10`-`p90` interval.

### `decide forecast [flags] [instructions]`
Flags: Same grid flags as `estimate`, plus `--horizon <1-64>` (required) and `--interval <step|minute|hour|day|week|month|quarter|year>` (required).

JSON output: `{"value":..., "null_probability":..., "steps":[{...}], "confidence":..., "model":..., "usage":...}`.

### `decide box --media <image> [flags] <instructions>`
Flags: `-a/--all` (every instance; Liquid), `--max <n>` (with `--all`), `--count` (with `--all`: print only the count, `N+` when the model filled every slot).

Plain output: `top bottom left right` (normalized `[0,1]`), one line per box with `--all`. Exits `1` when nothing is found. TypeSafe has no "not found" answer: it always returns a box, so check `confidence` in `--json` output.

JSON output: `{"box":{"region":{"top":0.25,"bottom":0.82,"left":0.44,"right":0.84},"found":0.97},"confidence":0.9,"model":"jev-1.14.0"}`. When the object isn't found, `region` is absent and `found` keeps the provider's probability. With `--all`: `{"boxes":[{"region":{...},"confidence":0.88}],"count":2,"at_least":false,"presence":[0.99,0.97,0.03],"model":"d1.2"}`.

### `decide spans [flags] <instructions>`
Finds every passage that matches (e.g. personal data, quotes, clauses). Liquid `d1.2` family, or Perplexity `pplx-decider-v1.3` models (plain text input, no images, no `--max`).

Flags: `--name` (default `spans`), `--max <n>` (Liquid).

Plain output: one `start<TAB>end<TAB>text` line per match (Unicode code point offsets, end exclusive; tab, newline, carriage return, and backslash escaped as `\t`, `\n`, `\r`, `\\`). Batch mode prints one line per item with the escaped texts tab-separated. Exits `1` when nothing matches (single input).

JSON output: `{"matches":[{"text":"ada@example.com","start":10,"end":25,"score":0.98}],"count":1,"at_least":false,"model":"d1.2"}`. For `--json-input`, matches carry `path` (JSON Pointer).

### `decide models [--known] [--json]`
Lists config entries (name, provider, model, default/`[defaults]` kinds, question kinds each can do; `kind?` = not in the matrix) and providers with API keys in the environment. `--known` prints the built-in capability matrix. No network calls, no secrets read.

### `decide ask [flags]`
Flags:
- `-Q, --questions <file>`: JSON array `[Question,...]` or `{"questions":[...]}`
- `--questions-json <json>`: Inline JSON spec
- `--yes <name:instructions>` (repeatable)
- `--choose <name:opt1,opt2,...:instructions>` (repeatable)
- `--score <name:lvl1,lvl2,...:instructions>` (repeatable)
- `--multi <name:opt1,opt2,...:instructions>` (repeatable; multi-choice)
- `--spans <name:instructions>` (repeatable)
- `-t, --threshold <num>` (default `0.5`), `--prob`

Plain output per answer type: multi-choice → selected values joined with `,`; box → `top bottom left right` or `not found`; boxes → count (`N+` when capped); spans → escaped texts joined with tabs. JSON answers carry `"type"` (`predicate`, `choice`, `multi_choice`, `score`, `box`, `boxes`, `spans`, `extraction`, `estimate`, `forecast`); multi-choice puts the selected list in `answer`, spans use `matches`, boxes use `boxes`/`count`.

JSON spec example (matches `gai/x/classifier.Question`; unknown fields are rejected):
```json
[
  {"name": "refund", "instructions": "Requests a refund?", "predicate": {}},
  {"name": "team", "instructions": "Owning team?", "choice": {"options": [{"value": "billing"}, {"value": "support"}]}},
  {"name": "urgency", "instructions": "Urgency", "score": {"levels": [{"label": "low"}, {"label": "high"}]}}
]
```

Every `classifier.Question` kind is accepted: `"multi_choice": {"options": [...]}`, `"box": {}`, `"boxes": {"max": 10}`, `"spans": {"max": 20}`, `"extraction": {"type": "number", "unit": "USD"}`, `"estimate": {"min": 0, "max": 100, "step": 1}`, `"forecast": {...}`.
