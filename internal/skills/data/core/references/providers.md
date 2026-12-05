# Reference: Providers, Models, and Limits

## Capability matrix

`decide` checks this matrix before every call (`decide models --known` prints it). ✓ supported; ✗ the provider's API or that model can't do it (exit `2` before any network call); ? unknown, sent to the provider.

| Provider and model | yes | choose | choose --multi | score | extract | estimate | forecast | box | box --all | spans |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `openai` `gpt-6-luna` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| `typesafe` `jev-1.14.0` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✓ | ✗ | ✗ |
| `typesafe` `jev-1.13.0` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| `perplexity` `pplx-decider-v1.3`, `pplx-decider-flash-v1.3` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✓ |
| `perplexity` `pplx-decider-v1.2`, `-flash-v1.2`, `-v1-27b`, `-v1.1-27b` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| `cloudflare` `@cf/cloudflare/clef`, `clef-flash`, `clef-omni` | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| `cloudflare` `@cf/cloudflare/clairic` | ✗ | ✗ | ✗ | ✗ | ✓ all types | ✓ | ✓ | ✗ | ✗ | ✗ |
| `liquid` `d1.2`, `d1.2-ultra`, `d1.3-ultra` | ✓ | ✓ | ✓ | ✓ | ✓ text, number, date | ✓ numeric | ✗ | ✓ | ✓ | ✓ |
| `liquid` `d1`, `d1.1`, `d1-ultra` (deprecated) | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |
| `openrouter` System One (`typesafe/jev-1.13`) | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ (? for other models) | ✗ | ✗ |
| `openrouter` Decisions (`perplexity/...`, `liquid/...`) | ✓ | ✓ | ✗ | ✓ | ✗ | ✗ | ✗ | ✗ | ✗ | ✗ |

## Providers, credentials, and defaults

| Provider | Env vars (without a config entry) | Default model |
| --- | --- | --- |
| `openai` | `OPENAI_API_KEY` | `gpt-6-luna` |
| `cloudflare` | `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | `@cf/cloudflare/clef`; `@cf/cloudflare/clairic` for extract/estimate/forecast |
| `typesafe` | `TYPESAFE_API_KEY` | `jev-1.13.0`; `jev-1.14.0` for `box` |
| `perplexity` | `PERPLEXITY_API_KEY` | `pplx-decider-v1.1-27b`; `pplx-decider-v1.3` for `spans` |
| `openrouter` | `OPENROUTER_API_KEY` | `typesafe/jev-1.13` |
| `liquid` | `LIQUID_API_KEY` | `d1.2` |

Config entries can instead get each key from a shell command (`api_key_command`, see `--ref config`).

## Auto-detection

With no `--use`, `--provider`, `DECIDE_USE`, `DECIDE_PROVIDER`, or config default, `decide` picks the first provider in the order `openai` → `cloudflare` → `typesafe` → `perplexity` → `openrouter` → `liquid` whose API keys are set and whose default model can do every question kind in the request. In practice:

- `yes`, `choose`, `score` → the first configured provider.
- `extract`, `estimate`, `forecast` → Cloudflare Clairic; else Liquid `d1.2` (not `forecast`). Clairic stays first because it supports every extraction type and estimate option and forecasts; Liquid supports a subset and is used when it is the only one configured. An `ask` call mixing yes/choose/score with extraction or estimate questions goes to Liquid, the only provider that can mix them.
- `box` → TypeSafe `jev-1.14.0`; else Liquid.
- `box --all`, `choose --multi` → Liquid.
- `spans` → Perplexity `pplx-decider-v1.3`; else Liquid.

## Provider-specific notes

- **OpenAI Decisions**: Every question requires instructions. Supports boolean choice values via `decide ask -Q`. Forwards `--safety-id` as `safety_identifier`. Returns explicit refusals (`exit 4`). Needs an API key billed to an API organization; ChatGPT subscriptions can't reach Decisions.
- **Cloudflare Clef**: Full 3-part Workers AI route required for `-m` (e.g. `@cf/cloudflare/clef`, `@cf/cloudflare/clef-flash`, `@cf/cloudflare/clef-omni`). Up to 64 questions per call, 10 score levels, 255 choices. Every question requires non-blank instructions. Clef-Omni accepts audio and video.
- **Cloudflare Clairic**: Cannot mix `extract`/`estimate`/`forecast` with `yes`/`choose`/`score` in the same `decide ask` request. Accepts text and images only (not `--json-input` objects/arrays). Field names must match `^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`.
- **Liquid AI** (`d1.2` family): text or JSON input, PNG/JPEG/WebP images, and WAV/MP3/FLAC/OGG audio. `extract` supports `--type text|number|date` and `--unit` for numbers; `--integer`, `--decimals`, `--null-threshold`, `--items`, and other types exit `2`. `estimate` needs numeric `--min`/`--max` and an optional numeric `--step`; date grids, `--scale`, and `--null-threshold` exit `2`. Estimates report the median as `value` with `p10`/`p90`. Liquid can find the text but return a null `value` when it can't normalize it (for example `7 dollars` as a number); plain output is then empty, and `--json` shows the `text` and `found` probability. `box` and `box --all` need exactly one image. Ask `spans` alone for best recall; for JSON input, span offsets count the input rendered with two-space indentation. Liquid reports a model that can't answer a question kind as HTTP 422.
- **Perplexity**: `spans` (sent as `locate`) works only on the v1.3 models, needs plain-text input with no images, and has no `--max`.
- **TypeSafe**: `box` needs `jev-1.14.0` and an image (`jev-1.13.0` rejects box questions with HTTP 400). Images are experimental upstream. TypeSafe always returns a box, even when the object is absent, so `box` never exits `1` on TypeSafe; use `--json` and check `confidence`, which is low for an absent object.
- **OpenRouter**: Models prefixed with `perplexity/` or `liquid/` use the Decisions API (`https://openrouter.ai/api/alpha`); others use System One (`https://openrouter.ai/api/v1`). A config entry can force either with `api = "decisions"` or `api = "system-one"`. OpenRouter Decisions rejects `spans` questions.
- **Custom endpoints**: Use `--base-url`, the entry's `base_url`, or `DECIDE_BASE_URL` with the API prefix (e.g. `/v1`), excluding the final endpoint path (`/decisions`, `/systemone`, `/accounts/...`).
