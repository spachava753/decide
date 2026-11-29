package cli

const commonFlagsHelp = `Common Flags:
  -p, --provider <name>      Provider: openai, cloudflare, typesafe, perplexity, openrouter
                             (env: DECIDE_PROVIDER; auto-detected from API keys if omitted)
  -m, --model <name>         Model name (env: DECIDE_MODEL; defaults per provider/command)
      --base-url <url>       Custom API base URL (env: DECIDE_BASE_URL)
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
  choose     Select one option from a set
  score      Rate input on an ordered scale (returns probability-weighted score)
  extract    Extract a typed value (text, number, date, duration, list) [Clairic]
  estimate   Estimate a number or date on a bounded grid [Clairic]
  forecast   Forecast a sequence of estimates on a grid [Clairic]
  box        Locate an object in an image [TypeSafe Jev 1.14+]
  ask        Answer multiple questions in a single request (JSON or flags)
  skills     List and print bundled agent skill guides
  version    Print version
  help       Show help for a command

` + commonFlagsHelp + `
  -V, --version              Print version

Environment Variables:
  DECIDE_PROVIDER         Default provider when --provider is omitted
  DECIDE_MODEL            Default model when --model is omitted
  DECIDE_BASE_URL         Default custom base URL
  DECIDE_TIMEOUT          Default per-request timeout (e.g. 30s)
  DECIDE_SAFETY_ID        Default OpenAI safety_identifier
  OPENAI_API_KEY          OpenAI Decisions API key (default model: gpt-6-luna)
  CLOUDFLARE_ACCOUNT_ID   Cloudflare account ID (required for cloudflare)
  CLOUDFLARE_API_TOKEN    Cloudflare Workers AI token (clef / clairic)
  TYPESAFE_API_KEY        TypeSafe System One API key (jev-1.13.0 / jev-1.14.0)
  PERPLEXITY_API_KEY      Perplexity Decisions API key (pplx-decider-v1.1-27b)
  OPENROUTER_API_KEY      OpenRouter API key (typesafe/jev-1.13 or perplexity/...)

Exit Codes:
  0  Success (for 'yes': true / probability >= threshold)
  1  For 'yes': false / probability < threshold
  2  Usage, flag, configuration, or validation error
  3  Provider API, network, timeout, or decoding error
  4  Model refused to answer

Examples:
  if cat email.txt | decide yes "Is this a newsletter?"; then echo "archive"; fi
  cat ticket.txt | decide choose "Route this ticket" --options billing,technical,sales
  cat review.txt | decide score "Rate customer satisfaction" --levels poor,ok,great --json
  cat invoice.txt | decide extract --type date "Invoice due date"
  cat tickets.ndjson | decide yes --ndjson --field body --filter "Asks for a refund?"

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
	case "ask":
		return askHelp(), true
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

Flags:
  -o, --option <val[=desc]>  Option value with optional description (repeatable)
      --options <a,b,c>      Comma-separated option values

` + commonFlagsHelp + `

Examples:
  cat ticket.txt | decide choose "Which team?" --options billing,technical,sales
  cat ticket.txt | decide choose "Route this ticket" \
    -o "billing=Invoices and refunds" \
    -o "technical=Bugs and outages" \
    -o "sales=Pricing and demos" --json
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
	return `decide extract - extract a typed value from input (Cloudflare Clairic)

Usage:
  decide extract [flags] [instructions]

Defaults to Cloudflare Clairic (@cf/cloudflare/clairic) when CLOUDFLARE_* env
vars are set and --provider/--model are omitted.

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
	return `decide estimate - predict a numeric or date value on a bounded grid (Cloudflare Clairic)

Usage:
  decide estimate --min <low> --max <high> [flags] [instructions]

Bounds must be both numbers or both ISO dates (YYYY-MM-DD), with min < max.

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
	return `decide box - locate an object in an image (TypeSafe Jev 1.14+)

Usage:
  decide box --media <image> [flags] <instructions>

Prints normalized coordinates 'top bottom left right' (each in [0, 1]).
Defaults to TypeSafe (jev-1.14.0) when TYPESAFE_API_KEY is set.

` + commonFlagsHelp + `

Examples:
  decide box --media kitchen.png "Locate the red mug"
  decide box --media kitchen.png "Locate the red mug" --json
`
}

func askHelp() string {
	return `decide ask - answer multiple questions in a single request

Usage:
  decide ask [flags]

Specify questions from a JSON spec file (--questions), inline JSON
(--questions-json), and/or repeatable inline flags (--yes, --choose, --score).
Plain output prints 'name<TAB>value' per line (or one tab-separated row per
item in batch mode). JSON output maps question names to answer objects.

Flags:
  -Q, --questions <file>                     JSON file ([Question,...] or {"questions":[...]})
      --questions-json <json>                Inline JSON question spec
      --yes <name:instructions>              Add a predicate question (repeatable)
      --choose <name:a,b,...:instructions>   Add a choice question (repeatable)
      --score <name:a,b,...:instructions>    Add a score question (repeatable)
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
  get <name> --ref <ref>     Print one reference (repeatable, e.g. commands, providers, pipelines)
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
