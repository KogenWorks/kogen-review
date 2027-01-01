# Reuse prompt prefix across review rounds

Slug: reuse-prompt-prefix-across-rounds
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Reuse prompt prefix across review rounds

Repo: `KogenWorks/kogen-review`

### Problem
Across the last 30 completed runs, the `review` role had the lowest prompt cache hit rate at `76.9%` (`1,284,745` cached / `1,669,676` input tokens, `384,839` cache-write tokens across 17 rounds), compared to `build` at `86.4%` (11 rounds).

### Need
Keep the review system prompt and static repository context prefix byte-stable across rounds, moving per-round diffs and findings after the cached prefix.

### Acceptance
1. Review prompt cache hit rate rises above `85%` on multi-round runs.
2. Review verdict accuracy and output format remain unchanged.
