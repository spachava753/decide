package cli

const commonFlagsHelp = `Model Flags:
  -u, --use <entry>          Model entry from the config file (env: DECIDE_USE;
                             default: the config's [defaults]/default entry)
      --config <path>        Config file (env: DECIDE_CONFIG;
                             default: $XDG_CONFIG_HOME/decide/config.toml)
  -p, --provider <name>      Provider without a config entry: openai, cloudflare, typesafe,
                             perplexity, openrouter, liquid (env: DECIDE_PROVIDER;
                             auto-detected from API keys if no entry or provider is set)
  -m, --model <name>         Model name (overrides the entry's model; env: DECIDE_MODEL
                             applies only without an entry)
      --base-url <url>       Custom API base URL (env: DECIDE_BASE_URL, without an entry)

Request Flags:
      --timeout <dur>        Per-request timeout (env: DECIDE_TIMEOUT, default: 30s)
      --safety-id <id>       End-user safety identifier for OpenAI (env: DECIDE_SAFETY_ID)
  -H, --header <k:v>         Extra HTTP header 'Name: Value' (repeatable)

Input Flags:
  -i, --input <text>         Provide input text as a flag instead of reading stdin
  -f, --file <path>          Read input from a file ('-' for stdin)
      --json-input           Parse input as JSON (string, object, or array)
      --media <path>         Attach an image, audio, or video file (repeatable)

Stream / Batch Flags:
      --lines                Classify each line from stdin/--file as a separate request
      --ndjson               Classify each JSON record line from stdin/--file
      --field <path>         Dot-path field to extract from each --ndjson record
      --include-input        Include original input in batch --json output
  -c, --concurrency <n>      Max concurrent requests in stream mode (default: 1)
      --continue-on-error    Continue processing remaining items after an item error

Output Flags:
  -j, --json                 Output JSON (NDJSON in --lines/--ndjson mode)
  -h, --help                 Show help`

func rootHelp() string {
	return `decide - query decision models from the command line

Usage:
  decide [flags] <command> [command flags] [args]

Commands:
  yes        Ask a yes/no question (exits 0 for yes, 1 for no)
  choose     Select one option from a set (--multi: every option that applies [Liquid])
  score      Rate input on an ordered scale (returns probability-weighted score)
  extract    Extract a typed value (text, number, date, ...) [Clairic, Liquid]
  estimate   Estimate a number or date on a bounded grid [Clairic, Liquid]
  forecast   Forecast a sequence of estimates on a grid [Clairic]
  box        Locate an object in an image (--all: every instance) [Jev 1.14, Liquid]
  spans      Find every matching passage, e.g. personal data [Liquid, Perplexity v1.3]
  ask        Answer multiple questions in a single request (JSON or flags)
  models     List configured model entries and what each can do
  skills     List and print bundled agent skill guides
  version    Print version
  help       Show help for a command

` + commonFlagsHelp + `
  -V, --version              Print version

Config File:
  Named model entries live in $XDG_CONFIG_HOME/decide/config.toml (or
  ~/.config/decide/config.toml). The file never holds keys: an entry names a
  command (run with sh -c) whose stdout is the key:

    default = "jev"
    [models.jev]
    provider = "openrouter"
    model = "typesafe/jev-1.13"
    api_key_command = "printenv OPENROUTER_API_KEY"   # or op read ..., pass show ..., curl ...

  Run 'decide skills get core --ref config' for the full format.

Environment Variables:
  DECIDE_USE              Default model entry when --use is omitted
  DECIDE_CONFIG           Config file path
  DECIDE_PROVIDER         Default provider when no entry is selected
  DECIDE_MODEL            Default model when no entry is selected
  DECIDE_BASE_URL         Default custom base URL when no entry is selected
  DECIDE_TIMEOUT          Default per-request timeout (e.g. 30s)
  DECIDE_SAFETY_ID        Default OpenAI safety_identifier
  OPENAI_API_KEY          OpenAI Decisions API key (default model: gpt-6-luna)
  CLOUDFLARE_ACCOUNT_ID   Cloudflare account ID (required for cloudflare)
  CLOUDFLARE_API_TOKEN    Cloudflare Workers AI token (clef / clairic)
  TYPESAFE_API_KEY        TypeSafe System One API key (jev-1.13.0 / jev-1.14.0)
  PERPLEXITY_API_KEY      Perplexity Decisions API key (pplx-decider-v1.1-27b / v1.3 for spans)
  OPENROUTER_API_KEY      OpenRouter API key (typesafe/jev-1.13, perplexity/..., liquid/...)
  LIQUID_API_KEY          Liquid AI decisions API key (d1.2)

Exit Codes:
  0  Success (for 'yes': true / probability >= threshold)
  1  For 'yes': false; for 'box' and 'spans': nothing found
  2  Usage, flag, configuration, or validation error, including a model that
     can't do the requested question kind
  3  Provider API, network, timeout, or decoding error
  4  Model refused to answer

Examples:
  if cat email.txt | decide yes "Is this a newsletter?"; then echo "archive"; fi
  cat ticket.txt | decide choose "Route this ticket" --options billing,technical,sales
  cat review.txt | decide score "Rate customer satisfaction" --levels poor,ok,great --json
  cat invoice.txt | decide extract --type date "Invoice due date"
  cat tickets.ndjson | decide yes --ndjson --field body --filter "Asks for a refund?"
  cat note.txt | decide -u liquid spans "Personal data: names, emails, phone numbers"

Run 'decide <command> --help' for details on a specific command.
`
}

func subcommandHelp(name string) (string, bool) {
	switch name {
	case "yes":
		return yesHelp(), true
	case "choose":
		return chooseHelp(), true
	case "score":
		return scoreHelp(), true
	case "extract":
		return extractHelp(), true
	case "estimate":
		return estimateHelp(), true
	case "forecast":
		return forecastHelp(), true
	case "box":
		return boxHelp(), true
	case "spans":
		return spansHelp(), true
	case "ask":
		return askHelp(), true
	case "models":
		return modelsHelp(), true
	case "skills":
		return skillsHelp(), true
	default:
		return "", false
	}
}

func yesHelp() string {
	return `decide yes - ask a yes/no (predicate) question

Usage:
  decide yes [flags] <question>

In single-item mode, exits 0 when probability >= --threshold and 1 otherwise.
Refusals exit 4; usage errors exit 2; API/runtime errors exit 3.

Flags:
  -t, --threshold <num>   Probability threshold in [0, 1] (default: 0.5)
      --true <text>       Criteria describing when the answer is yes
      --false <text>      Criteria describing when the answer is no
  -q, --quiet             Suppress stdout; signal yes/no via exit code only
      --prob              Print the raw probability instead of yes/no
      --filter            In --lines/--ndjson mode, emit only items answered yes

` + commonFlagsHelp + `

Examples:
  if cat email.txt | decide yes -q "Is this a newsletter?"; then
    mv email.txt newsletters/
  fi
  echo "URGENT: prod DB down" | decide yes -t 0.8 --prob "Is this an outage?"
  cat messages.txt | decide yes --lines --filter "Is this a question?"
`
}

func chooseHelp() string {
	return `decide choose - pick one option from a set

Usage:
  decide choose [flags] [question]

Provide at least two options using -o/--option (repeatable) and/or --options.
Use 'value=description' with -o to describe when an option applies.

With --multi, the model judges each option separately and selects every one
that applies (zero, one, or several). Plain output prints one selected value
per line; --json prints "answers" and each option's own probability.
Multi-choice needs a Liquid d1.2-family model.

Flags:
  -o, --option <val[=desc]>  Option value with optional description (repeatable)
      --options <a,b,c>      Comma-separated option values
      --multi                Select every option that applies (multi-choice)

` + commonFlagsHelp + `

Examples:
  cat ticket.txt | decide choose "Which team?" --options billing,technical,sales
  cat ticket.txt | decide choose "Route this ticket" \
    -o "billing=Invoices and refunds" \
    -o "technical=Bugs and outages" \
    -o "sales=Pricing and demos" --json
  cat article.txt | decide -u liquid choose --multi "Which topics apply?" \
    --options politics,sports,business,science
`
}

func scoreHelp() string {
	return `decide score - rate input on an ordered scale

Usage:
  decide score [flags] [question]

Levels are ordered from lowest (index 0) to highest (index N-1).
The returned score is the probability-weighted average across level indices.

Flags:
  -l, --level <lbl[=desc]>   Ordered level label with optional description (repeatable)
      --levels <a,b,c>       Comma-separated level labels, lowest to highest

` + commonFlagsHelp + `

Examples:
  cat review.txt | decide score "How positive is this review?" --levels negative,neutral,positive
  cat bug.txt | decide score "Rate severity" \
    -l "low=Cosmetic issue" \
    -l "medium=Degraded workflow" \
    -l "high=Outage or data loss" --json
`
}

func extractHelp() string {
	return `decide extract - extract a typed value from input (Cloudflare Clairic, Liquid)

Usage:
  decide extract [flags] [instructions]

Without an entry or provider, uses Cloudflare Clairic (@cf/cloudflare/clairic)
when CLOUDFLARE_* env vars are set, else Liquid d1.2 when LIQUID_API_KEY is set.
Clairic supports every option. Liquid supports --type text, number, or date and
--unit for numbers, and also reports the value as written ("text"), the unit
it read ("unit"), and its found probability ("found") in --json output.

Flags:
      --name <name>             Field name (default: value)
  -T, --type <type>             text, number, date, time, datetime, duration, list (default: text)
      --items <type>            Element type for --type list: text, number, date
      --unit <unit>             Unit label for numbers or duration unit
                                (seconds, minutes, hours, days, weeks, months, years)
      --integer                 Request integral numbers or durations
      --decimals <0-6>          Decimal places for numbers, durations, or number lists
      --null-threshold <num>    Absence probability threshold in (0, 1]

` + commonFlagsHelp + `

Examples:
  echo "Invoice issued Oct 20, 2026, net 30." | decide extract --type date "Invoice due date"
  cat receipt.txt | decide extract --type number --decimals 2 --unit USD "Total amount" --json
`
}

func estimateHelp() string {
	return `decide estimate - predict a numeric or date value on a bounded grid (Clairic, Liquid)

Usage:
  decide estimate --min <low> --max <high> [flags] [instructions]

Bounds must be both numbers or both ISO dates (YYYY-MM-DD), with min < max.
Clairic supports every option. Liquid supports numeric bounds and a numeric
--step, and reports a median with a 10th-90th percentile interval (p10, p90).

Flags:
      --name <name>             Field name (default: estimate)
      --min <num|YYYY-MM-DD>    Lower bound (required)
      --max <num|YYYY-MM-DD>    Upper bound (required)
      --step <num|month|year>   Grid step (numeric date steps are in days)
      --scale <linear|log>      Grid scale
      --null-threshold <num>    Absence probability threshold in (0, 1]

` + commonFlagsHelp + `

Examples:
  echo "Invoice net 30, reliable customer." | \
    decide estimate --min 0 --max 120 --step 1 "Days until payment" --json
`
}

func forecastHelp() string {
	return `decide forecast - predict a sequence of estimates on a grid (Cloudflare Clairic)

Usage:
  decide forecast --min <low> --max <high> --horizon <n> --interval <unit> [flags] [instructions]

Flags:
      --name <name>             Field name (default: forecast)
      --min <num|YYYY-MM-DD>    Lower bound (required)
      --max <num|YYYY-MM-DD>    Upper bound (required)
      --step <num|month|year>   Grid step
      --scale <linear|log>      Grid scale
      --null-threshold <num>    Absence probability threshold in (0, 1]
      --horizon <1-64>          Number of forecast steps (required)
      --interval <unit>         step, minute, hour, day, week, month, quarter, year (required)

` + commonFlagsHelp + `

Examples:
  cat metrics.txt | decide forecast --min 0 --max 1000 --step 10 \
    --horizon 4 --interval week "Weekly signups" --json
`
}

func boxHelp() string {
	return `decide box - locate objects in an image (TypeSafe Jev 1.14, Liquid d1.2)

Usage:
  decide box --media <image> [flags] <instructions>

Prints normalized coordinates 'top bottom left right' (each in [0, 1]).
Exits 1 when the object is not found (or, with --all, when none are found).
TypeSafe always returns a box, even for an absent object; check its
confidence with --json.

With --all, asks for every instance (a boxes question, Liquid only) and prints
one box per line; --count prints only how many, with a trailing '+' when the
model filled every slot and the image may contain more.

Flags:
  -a, --all                  Locate every instance
      --max <n>              With --all: most instances to locate
      --count                With --all: print only the count

` + commonFlagsHelp + `

Examples:
  decide box --media kitchen.png "Locate the red mug"
  decide -u liquid box --all --count --media crowd.jpg "People"
  decide -u liquid box --all --media shelf.png "Cereal boxes" --json
`
}

func spansHelp() string {
	return `decide spans - find every passage of the input that matches (Liquid, Perplexity v1.3)

Usage:
  decide spans [flags] <instructions>

Plain output prints one match per line: 'start<TAB>end<TAB>text', with
Unicode code point offsets (end exclusive) and tabs, newlines, and backslashes
in text escaped. In --lines/--ndjson mode each input prints one line of
tab-separated matches. Exits 1 when nothing matches (single input only).

Perplexity (pplx-decider-v1.3 models, as 'locate') needs plain text input with
no images and has no --max. Liquid counts offsets for JSON input in the input
rendered with two-space indentation, and recommends asking spans alone.

Flags:
      --name <name>          Question name (default: spans)
      --max <n>              Most passages to return (Liquid)

` + commonFlagsHelp + `

Examples:
  cat note.txt | decide -u liquid spans "Personal data: names, emails, phone numbers"
  cat contract.txt | decide spans -p perplexity "Clauses about termination" --json
`
}

func modelsHelp() string {
	return `decide models - list configured model entries and what each can do

Usage:
  decide models [--config <path>] [--json]
  decide models --known [--json]

Lists the config file's model entries, the default entry, the [defaults]
question kinds each entry serves, and the question kinds each entry's model
can do according to decide's built-in capability matrix. Kinds marked '?' are
not in the matrix (for example an unlisted model); decide sends those and lets
the provider decide. Also lists providers whose API keys are set in the
environment. Makes no network calls and reads no secrets.

--known prints the built-in matrix of known models instead.

Flags:
      --config <path>        Config file (env: DECIDE_CONFIG)
      --known                Print the built-in capability matrix
  -j, --json                 Output JSON
  -h, --help                 Show help
`
}

func askHelp() string {
	return `decide ask - answer multiple questions in a single request

Usage:
  decide ask [flags]

Specify questions from a JSON spec file (--questions), inline JSON
(--questions-json), and/or repeatable inline flags (--yes, --choose, --score,
--multi, --spans). JSON specs accept every question kind: predicate, choice,
multi_choice, score, box, boxes, spans, extraction, estimate, forecast.
Plain output prints 'name<TAB>value' per line (or one tab-separated row per
item in batch mode). JSON output maps question names to answer objects.

Flags:
  -Q, --questions <file>                     JSON file ([Question,...] or {"questions":[...]})
      --questions-json <json>                Inline JSON question spec
      --yes <name:instructions>              Add a predicate question (repeatable)
      --choose <name:a,b,...:instructions>   Add a choice question (repeatable)
      --score <name:a,b,...:instructions>    Add a score question (repeatable)
      --multi <name:a,b,...:instructions>    Add a multi-choice question (repeatable)
      --spans <name:instructions>            Add a spans question (repeatable)
  -t, --threshold <num>                      Threshold for predicate yes/no (default: 0.5)
      --prob                                 Print raw probabilities for predicates in plain mode

` + commonFlagsHelp + `

Examples:
  cat ticket.txt | decide ask \
    --yes "refund:Does the customer request a refund?" \
    --choose "team:billing,technical,sales:Which team handles this?" \
    --score "urgency:low,medium,high:How urgent is this?" --json

  cat invoice.txt | decide ask -Q invoice_questions.json --json
`
}

func skillsHelp() string {
	return `decide skills - list and retrieve bundled agent skill content

Usage:
  decide skills [list|get] [flags]

Subcommands:
  list                       List bundled skills and their references (default)
  get <name> [name...]       Print a skill's guide
  get <name> --full          Print the skill guide plus all its references
  get <name> --ref <ref>     Print one reference (repeatable, e.g. commands, providers, config, pipelines)
  get --all                  Print every bundled skill

Flags:
  -j, --json                 Output as JSON
  -h, --help                 Show help

The bundled content always matches the installed decide binary version.

Examples:
  decide skills list
  decide skills get core
  decide skills get core --ref commands
  decide skills get core --full
`
}
