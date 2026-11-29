# Reference: Commands, Flags, and JSON Schemas

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success (for single-item `yes`: probability >= `--threshold`) |
| `1` | Single-item `yes`: probability < `--threshold` |
| `2` | Usage, flag, configuration, missing input, or request validation error |
| `3` | Provider API, network, timeout, or response decoding error |
| `4` | Model refused to answer |

## Common flags (accepted before or after subcommand)

- `-p, --provider <name>`: `openai`, `cloudflare`, `typesafe`, `perplexity`, `openrouter` (`DECIDE_PROVIDER`)
- `-m, --model <name>`: Model override (`DECIDE_MODEL`)
- `--base-url <url>`: Custom API base URL (`DECIDE_BASE_URL`)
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
Flags: `-o/--option <val[=desc]>` (repeatable), `--options <a,b,c>`. At least 2 distinct options required.

JSON output:
```json
{"answer":"billing","probabilities":[{"value":"billing","probability":0.91},{"value":"support","probability":0.09}],"confidence":0.89,"model":"gpt-6-luna"}
```

### `decide score [flags] [question]`
Flags: `-l/--level <lbl[=desc]>` (repeatable), `--levels <a,b,c>`. Levels are indexed `0..N-1` from lowest to highest; the score is their probability-weighted average.

JSON output:
```json
{"score":1.73,"levels":[{"index":0,"label":"low","probability":0.05},{"index":1,"label":"medium","probability":0.17},{"index":2,"label":"high","probability":0.78}],"model":"gpt-6-luna"}
```

### `decide extract [flags] [instructions]`
Flags: `--name` (default `value`), `-T/--type` (`text`, `number`, `date`, `time`, `datetime`, `duration`, `list`; default `text`), `--items` (`text`, `number`, `date` for lists), `--unit`, `--integer`, `--decimals <0-6>`, `--null-threshold <(0,1]>`.

JSON output: `{"value":..., "guess":..., "null_probability":..., "span":[start,end], "spans":[...], "confidence":..., "model":..., "usage":...}`. Explicit absence sets `"value": null`.

### `decide estimate [flags] [instructions]`
Flags: `--name` (default `estimate`), `--min <num|YYYY-MM-DD>` (required), `--max <num|YYYY-MM-DD>` (required), `--step <num|month|year>`, `--scale <linear|log>`, `--null-threshold <(0,1]>`.

JSON output: `{"value":..., "mean":..., "median":..., "p10":..., "p90":..., "below_probability":..., "above_probability":..., "null_probability":..., "quantiles":[...], "confidence":..., "model":..., "usage":...}`.

### `decide forecast [flags] [instructions]`
Flags: Same grid flags as `estimate`, plus `--horizon <1-64>` (required) and `--interval <step|minute|hour|day|week|month|quarter|year>` (required).

JSON output: `{"value":..., "null_probability":..., "steps":[{...}], "confidence":..., "model":..., "usage":...}`.

### `decide box --media <image> [flags] <instructions>`
JSON output: `{"box":{"top":0.25,"bottom":0.82,"left":0.44,"right":0.84},"confidence":0.9,"model":"jev-1.14.0"}`.

### `decide ask [flags]`
Flags:
- `-Q, --questions <file>`: JSON array `[Question,...]` or `{"questions":[...]}`
- `--questions-json <json>`: Inline JSON spec
- `--yes <name:instructions>` (repeatable)
- `--choose <name:opt1,opt2,...:instructions>` (repeatable)
- `--score <name:lvl1,lvl2,...:instructions>` (repeatable)
- `-t, --threshold <num>` (default `0.5`), `--prob`

JSON spec example (matches `gai/x/classifier.Question`; unknown fields are rejected):
```json
[
  {"name": "refund", "instructions": "Requests a refund?", "predicate": {}},
  {"name": "team", "instructions": "Owning team?", "choice": {"options": [{"value": "billing"}, {"value": "support"}]}},
  {"name": "urgency", "instructions": "Urgency", "score": {"levels": [{"label": "low"}, {"label": "high"}]}}
]
```
