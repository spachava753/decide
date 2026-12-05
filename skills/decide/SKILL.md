---
name: decide
description: CLI for decision models (OpenAI Decisions, Cloudflare Clef & Clairic, TypeSafe Jev, Perplexity Decisions, Liquid AI d1, OpenRouter) that answer typed questions with calibrated probabilities in one forward pass. Use when classifying text, files, JSON streams, or media from the shell, routing items into one or several categories, gating shell pipelines with yes/no exit codes, scoring on an ordered rubric, extracting typed values/dates/numbers, estimating or forecasting on a grid, locating or counting objects in images, finding passages such as personal data, or filtering lines/NDJSON with calibrated probabilities. Triggers include "classify this", "filter these lines/records", "route this ticket/email", "score this on a scale", "run a decision model", "use decide", or building Unix pipelines that need fast structured decisions instead of free-form LLM generation.
allowed-tools: Bash(decide:*)
---

# decide

Unix-friendly CLI for decision models built on `gai/x/classifier`. Answers yes/no predicates, single and multi-label choices, ordered scores, typed extractions, grid estimates/forecasts, image bounding boxes and counts, text spans, and multi-question specs from stdin, files, or NDJSON streams, using named model entries from a config file or provider API keys in the environment.

Install: `go install github.com/spachava753/decide@latest`

## Start here

This file is a discovery stub, not the full usage guide. Before running `decide` commands, load the guide bundled with the installed CLI:

```bash
decide skills get core
```

The core guide ends with a table of focused references (`--ref commands`, `--ref providers`, `--ref config`, `--ref pipelines`). Use `decide skills get core --full` only when you need every reference at once.

The binary embeds its skill content directly, so `decide skills get` always matches the installed version. Run `decide skills list` to see available skills and references.
