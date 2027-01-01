# Use diff-first Review payload in kogen-review

Slug: adopt-kogen-review-diff-first-20270101
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Use diff-first Review payload in kogen-review

### Problem
`kogen-review` sends full file context in Review payloads, inflating input token usage without improving defect recall. Lab experiment `review-diff-only-vs-full-context-gemini-20270101` (WIN) measured a 37.06% input token reduction with 6/6 recall using a diff-first Review payload.

### Need
Switch `kogen-review` to send a diff-first Review payload by default, fetching full file context only when explicitly requested or needed for a specific finding.

### Acceptance
1. `kogen-review` constructs Review payloads diff-first by default instead of embedding full file contents.
2. Review recall and existing `kogen-review` tests pass with the diff-first payload.
3. Input payload size is measurably smaller on multi-file diffs compared to full-context mode.
