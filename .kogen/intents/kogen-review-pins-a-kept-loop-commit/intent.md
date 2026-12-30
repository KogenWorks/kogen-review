# Pin Review's loop component to a kept commit

Slug: kogen-review-pins-a-kept-loop-commit
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Pin Review's loop component to a kept commit

Slug: kogen-review-pins-a-kept-loop-commit

### Problem
Kogen Review cannot be built from an empty Go module cache. It requires the Kogen loop component at a commit (9cd7de2a8726, 15 Dec 2026) that is no longer on any branch or tag of the component's repository. On 30 Dec 2026, on a Linux host with an empty module cache, Review's declared checks compile, vet, go-test and spec all failed with "invalid version: unknown revision 9cd7de2a8726", and failed the same way when run again. Hosts that downloaded the commit earlier still pass, so the fault is invisible there. A new host or a customer building Review hits it.

### Need
Review requires only component versions that a fresh machine can download: versions whose commits are on a branch or tag of their repositories. Review behaves as it does today. The other components Review requires may move as far as is needed to agree with each other, no further.

A test of the repository fails when a required Kogen component version cannot be found on its repository's branches or tags, naming the component and version.

### Acceptance
1. With an empty module cache, Review's setup and all its declared checks pass.
2. A test tries a required component version that is on no branch or tag: it fails and names it.
3. Review's existing tests pass unchanged.
