# Changelog

All notable changes to `decide` are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-11-29

### Added

- Decision subcommands backed by `github.com/spachava753/gai/x/classifier`: `yes`, `choose`, `score`, `extract`, `estimate`, `forecast`, `box`, and multi-question `ask`.
- Provider wiring and environment auto-detection for OpenAI Decisions, Cloudflare Workers AI (Clef and Clairic), TypeSafe System One (Jev), Perplexity Decisions, and OpenRouter.
- Unix pipeline ergonomics: stdin default with fast TTY failure, `-i/--input`, `-f/--file`, `--json-input`, repeatable `--media` attachments, shell condition exit codes on `yes` (`0` yes, `1` no, `2` usage, `3` error, `4` refusal), exact `big.Rat` threshold comparison, plain stdout by default, and `--json` / NDJSON output preserving provider `json.Number` values.
- Stream/batch execution via `--lines` and `--ndjson` with nested `--field` extraction, `yes --filter`, order-preserving concurrent workers (`-c/--concurrency`), `--include-input`, and `--continue-on-error`.
- Embedded agent skill served by `decide skills` (`list`, `get core`, `--ref`, `--full`) plus installable discovery stub at `skills/decide/SKILL.md`.
- Build-time version injection via `-ldflags` (`Makefile`) with Go module build-info fallback.
