# Block a Review whenever any check fails

Slug: kogen-review-no-excused-checks
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Block a Review whenever any check fails

Slug: kogen-review-no-excused-checks

### Problem
When a configured check fails during Review, Review runs it again on the candidate and on the base commit, and goes on if the second run passes or if the base run fails too, for any reason. So a change with a failing check can be approved.

The owner: "whole purpose of Kogen is that a change CAN'T POSSIBLY LAND IF IT DOESN'T PASS ALL THE CHECKS".

### Need
Review starts only when every configured check passes on the candidate. A failing check ends Review with the verification error it gave before reruns were added, naming the check and showing its output, with no model request. It is not run again and not compared with the base, and nothing is reported as excused or unreliable.

Stays: the setup commands, the order of checks and everything Review does when all checks pass.

### Acceptance
1. A test gives Review a candidate with a check that fails on the candidate and also on the base: Review ends with a verification error and asks no model.
2. A test gives it a check that fails once and would pass on a second run: the same outcome.
3. A candidate whose checks all pass is reviewed as today.
