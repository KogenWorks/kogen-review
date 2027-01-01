# Scope committed intent path blocking in Review

Slug: kogen-review-scope-committed-intents
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Scope committed intent path blocking in Review

Slug: kogen-review-scope-committed-intents

### Problem
Commit `7e16594eb102` ("Block committed intent paths in Review") blocks every candidate diff that adds or modifies a file under `.kogen/intents/`. When `kogen` runs its release suite against `kogen-review` `7e16594eb102`, ten tests fail because `kogen`'s fixture repositories legitimately add `.kogen/intents/is-even/acceptance.feature` during setup and approval flows:

- `01-project-setup.feature:289` (checkout with spaces)
- `03-approval-and-build-start.feature:147` (current approval required)
- `03-approval-and-build-start.feature:160` (killed Build leaves no lock)
- `03-approval-and-build-start.feature:173` (stale lock removed)
- `03-approval-and-build-start.feature:221` (pre-existing failing check named at Build start)
- `03-approval-and-build-start.feature:247` (next Build waits after Build without commit)
- `04-building.feature:14` (builder starts with approved Intent)
- `04-building.feature:30` (completed windows reset locally)
- `04-building.feature:64` (shell stderr and ordered streamed calls)
- `04-building.feature:84` (input-requesting command fails at once)

### Need
Allow `kogen-review` to pass `kogen`'s release checks with `7e16594eb102` fixed in `kogen-review` itself rather than pinning `kogen` back to an older version. Review must only block unauthorized additions or modifications under `.kogen/intents/` when the Intent contract forbids committed intent paths — not unconditionally on every candidate diff that includes `.kogen/intents/` files.

Keep the native and external review blocking behaviour for the existing `review-block-committed-intents` scenarios, or ensure `kogen`'s suite passes against the updated `kogen-review`.

### Acceptance
1. `review-block-committed-intents` scenarios continue to pass in `kogen-review`.
2. `kogen` release checks that add `.kogen/intents/is-even/acceptance.feature` no longer fail with `committed intent path .kogen/intents/is-even/acceptance.feature must not be added or modified under .kogen/intents/`.
