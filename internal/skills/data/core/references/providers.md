# Reference: Providers, Models, and Limits

## Provider matrix

| Provider (`-p`) | Env vars | Default model | Supported questions | Supported media |
| --- | --- | --- | --- | --- |
| `openai` | `OPENAI_API_KEY` | `gpt-6-luna` | `yes`, `choose` (string & bool), `score` | Up to 128 PNG/JPEG/WebP/GIF images |
| `cloudflare` (Clef) | `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | `@cf/cloudflare/clef` | `yes`, `choose`, `score` | Up to 4 PNG/JPEG/WebP images, 4 audio, 2 video (`@cf/cloudflare/clef-omni`) |
| `cloudflare` (Clairic) | `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | `@cf/cloudflare/clairic` | `extract`, `estimate`, `forecast` | Up to 4 PNG/JPEG/WebP images |
| `typesafe` | `TYPESAFE_API_KEY` | `jev-1.13.0` (`jev-1.14.0` for `box`) | `yes`, `choose`, `score`, `box` | PNG/JPEG images |
| `perplexity` | `PERPLEXITY_API_KEY` | `pplx-decider-v1.1-27b` | `yes`, `choose`, `score` | PNG/JPEG/WebP images |
| `openrouter` | `OPENROUTER_API_KEY` | `typesafe/jev-1.13` | Depends on route/model | Depends on route/model |

## Auto-detection order

When `--provider` and `DECIDE_PROVIDER` are unset:
1. `extract`, `estimate`, `forecast` → `cloudflare` (requires both `CLOUDFLARE_ACCOUNT_ID` and `CLOUDFLARE_API_TOKEN`)
2. `box` → `typesafe` (requires `TYPESAFE_API_KEY`)
3. All other commands → `openai` → `cloudflare` → `typesafe` → `perplexity` → `openrouter`

## Provider-specific notes

- **OpenAI Decisions**: Every question requires instructions. Supports boolean choice values via `decide ask -Q`. Forwards `--safety-id` as `safety_identifier`. Returns explicit refusals (`exit 4`).
- **Cloudflare Clef**: Full 3-part Workers AI route required for `-m` (e.g. `@cf/cloudflare/clef`, `@cf/cloudflare/clef-flash`, `@cf/cloudflare/clef-omni`). Up to 64 questions per call, 10 score levels, 255 choices. Every question requires non-blank instructions.
- **Cloudflare Clairic**: Cannot mix `extract`/`estimate`/`forecast` with `yes`/`choose`/`score` in the same `decide ask` request. Accepts text and images only (not `--json-input` objects/arrays). Field names must match `^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`.
- **OpenRouter**: Models prefixed with `perplexity/` (e.g. `-p openrouter -m perplexity/pplx-decider-v1.1-27b`) automatically route through `https://openrouter.ai/api/alpha`; all other models route through `https://openrouter.ai/api/v1` (TypeSafe System One protocol).
- **Custom endpoints**: Use `--base-url` (or `DECIDE_BASE_URL`) with the API prefix (e.g. `/v1`), excluding the final endpoint path (`/decisions`, `/systemone`, `/accounts/...`).
