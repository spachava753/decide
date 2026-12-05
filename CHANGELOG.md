# Changelog

All notable changes to `decide` are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Config file of named model entries (`$XDG_CONFIG_HOME/decide/config.toml`, else `~/.config/decide/config.toml`; override with `--config` or `DECIDE_CONFIG`). Each entry has a provider and optional model, base URL, and OpenRouter API. Credentials come from shell commands, `api_key_command` and Cloudflare's `account_id_command`, run with `sh -c`; their trimmed stdout is the secret, so any secret store works (environment variables, `.env` files, `op read`, `pass`, HTTP). Commands run lazily (selected entry only, after the capability check, at most once per invocation) under `command_timeout` (default `30s`). Empty output, non-zero exits, and timeouts are errors naming the entry and field and showing stderr, never stdout. An entry without a command uses the provider's usual environment variable. Literal-key fields and unknown keys are rejected.
- `-u`/`--use <entry>` and `DECIDE_USE` select an entry per call. The config's `default` entry, or its `[defaults]` entry for a question kind, applies when `--use` is omitted.
- `decide models` lists configured entries and the question kinds each can do; `decide models --known` prints the built-in capability matrix.
- Capability check before any network call or credential command: a model that can't do the requested question kind exits `2` with `model ... can't do <kind> questions` and lists known models and configured entries that can. Provider 400/404/422 rejections name the model and entry.
- Liquid AI decision models (`-p liquid`, `LIQUID_API_KEY`, default `d1.2`).
- `choose --multi` (multi-choice), `box --all` with `--max` and `--count` (every instance and object counts), and the new `spans` command (passages such as personal data; Liquid and Perplexity v1.3). `ask` gains `--multi` and `--spans`, and JSON specs accept every question kind.
- `extract --json` includes Liquid's `text`, `unit`, `found`, and `path`.
- OpenRouter routes `liquid/` models to its Decisions API; config entries can force `api = "decisions"` or `"system-one"`.

### Changed

- Requires `github.com/spachava753/gai` with Liquid and the question-kind superset.
- Auto-detection now picks the first provider with API keys whose default model can do every question kind, adding Liquid as a fallback: `extract`/`estimate` use Cloudflare Clairic first (it supports every option and forecasts) and Liquid when Cloudflare isn't configured; `box` uses TypeSafe, then Liquid; `spans` uses Perplexity `pplx-decider-v1.3`, then Liquid. Requests mixing yes/choose/score with extraction or estimates go to Liquid.
- `-p`/`--provider` and `DECIDE_PROVIDER` behave as before and ignore the config file. With no config file, nothing changes. `DECIDE_MODEL` and `DECIDE_BASE_URL` apply only when no config entry is selected.
- `box --json` reports `{"box":{"region":{...},"found":...}}` instead of top-level coordinates under `box`, following gai's `BoxAnswer`. `box` exits `1` when the object isn't found.
- Errors for missing credentials now name the environment variable (`missing API key for provider "openai" (environment variable OPENAI_API_KEY is not set)`).
- `classifier.ErrUnsupported` (a question kind or option the provider's API can't express) exits `2`.

## [0.1.0] - 2026-11-29

### Added

- Decision subcommands backed by `github.com/spachava753/gai/x/classifier`: `yes`, `choose`, `score`, `extract`, `estimate`, `forecast`, `box`, and multi-question `ask`.
- Provider wiring and environment auto-detection for OpenAI Decisions, Cloudflare Workers AI (Clef and Clairic), TypeSafe System One (Jev), Perplexity Decisions, and OpenRouter.
- Unix pipeline ergonomics: stdin default with fast TTY failure, `-i/--input`, `-f/--file`, `--json-input`, repeatable `--media` attachments, shell condition exit codes on `yes` (`0` yes, `1` no, `2` usage, `3` error, `4` refusal), exact `big.Rat` threshold comparison, plain stdout by default, and `--json` / NDJSON output preserving provider `json.Number` values.
- Stream/batch execution via `--lines` and `--ndjson` with nested `--field` extraction, `yes --filter`, order-preserving concurrent workers (`-c/--concurrency`), `--include-input`, and `--continue-on-error`.
- Embedded agent skill served by `decide skills` (`list`, `get core`, `--ref`, `--full`) plus installable discovery stub at `skills/decide/SKILL.md`.
- Build-time version injection via `-ldflags` (`Makefile`) with Go module build-info fallback.
