# Kogen review unreliable test rerun

Slug: kogen-review-unreliable-test-rerun
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### kogen-review-unreliable-test-rerun

### Problem
On `origin/main`, `kogen-review` runs configured checks once. If a flaky or timing-sensitive test outside the item's change fails by chance, `kogen-review` blocks or stops the Review without rerunning the failing check on the candidate or on the unchanged base.

### Need
When a configured check fails during `kogen-review`, `kogen-review` must rerun the failing check on the candidate and on the unchanged base commit.
- If the failing check passes when rerun on the candidate, or also fails on the unchanged base (not caused by the change), Review must continue instead of blocking the item, and the unreliable test must be recorded in the Review output/evidence so it can be filed once as its own issue.
- If the failing check consistently fails on the candidate and passes on the base (caused by the change), Review must still block the item.
- No check may be skipped or silenced.

### Acceptance
- A Review where an unrelated check fails once on the candidate but passes on rerun (or also fails on the base) is not blocked and proceeds.
- Evidence of the unreliable test (check name, candidate and base results) is recorded in the Review result.
- A Review where a check fails on the candidate on rerun and passes on the base still blocks the item.
- All configured checks still run; none are skipped or silenced.
