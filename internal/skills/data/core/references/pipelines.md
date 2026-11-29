# Reference: Pipeline & Batch Recipes

## Filter text lines like `grep`

```bash
cat comments.txt | decide yes --lines --filter -c 4 "Contains a bug report?"
```

## Filter NDJSON records on a nested field and pass to `jq`

```bash
cat tickets.ndjson \
  | decide yes --ndjson --field customer.message --filter -c 4 "Requests a refund?" \
  | jq -r '.id'
```

## Classify NDJSON records and inspect probabilities

```bash
cat emails.ndjson \
  | decide choose --ndjson --field subject --json --include-input -c 4 \
    "Classify email" --options newsletter,receipt,personal,alert \
  | jq -c 'select(.answer == "alert" and (.probabilities[] | select(.value=="alert") | .probability) >= 0.8)'
```

## Multi-question batch enrichment (TSV or NDJSON)

```bash
# Tab-separated columns matching question order
cat tickets.txt | decide ask --lines -c 4 \
  --yes "refund:Requests a refund?" \
  --choose "team:billing,technical,sales:Owning team?" \
  --score "urgency:low,medium,high:Urgency?"

# NDJSON with original input attached
cat tickets.ndjson | decide ask --ndjson --field body --json --include-input -c 4 \
  --yes "refund:Requests a refund?" \
  --choose "team:billing,technical,sales:Owning team?"
```

## Resilient batch runs

By default, batch mode stops on the first item error (exit `3`). Add `--continue-on-error` to finish the stream and inspect per-item errors (exit code is still `3` if any item failed):

```bash
cat items.txt | decide yes --lines --json --continue-on-error -c 4 "Needs review?" \
  | jq -c 'select(.error != null)'
```

## File-by-file with `xargs`

```bash
find emails/ -name '*.txt' -print0 | xargs -0 -I{} sh -c '
  if decide yes -q -f "$1" "Needs a reply today?"; then
    printf "%s\n" "$1"
  fi
' _ {}
```
