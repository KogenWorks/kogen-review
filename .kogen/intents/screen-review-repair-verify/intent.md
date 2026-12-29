# Return screen review repairs before blocking

Slug: screen-review-repair-verify
Model: not applicable — a single boolean flag on Session gates one verification return for a screen-review repair before blocking
Acceptance:
- .kogen/intents/screen-review-repair-verify/acceptance.feature
- features/steps/screen-review-repair-verify__steps.js
- features/steps/screen-review-repair-verify__driver/main.go

When a screen review is told to run no capture, repairs the candidate, and answers `changes`, Kogen previously exited immediately with `review_blocked` without verifying the repair.

Lab-commit: `refs/heads/lab/screen-review-repair-verify`
Tree: `c08be252c2cce142c53d8846bfbaeebe920d3b07`

Required changes:
- `review/independent.go`: add `ReturnedRepair` to `Session` and return a screen-review repair for verification once before blocking.
- `review/repair_return_test.go`: add unit tests covering screen repair return, screen block without repair, and non-screen review.
- `spec/prose/03-lifecycle-and-cli.md`: document the behavior.

## Proof size
A small Go driver (`features/steps/screen-review-repair-verify__driver/main.go`) is used because no existing acceptance step or fixture runs `review.Independent.Review` for a screen review that edits the candidate and submits `changes`.

## Decisions
- Detect a screen review using screenReviewGuidance and track the one-time return with ReturnedRepair bool on Session in review/independent.go (constraint: Preserve ReturnedRepair across Session rebuilds in retry and evaluate so a screen review repair is returned at most once.) (evidence: review/independent.go; review/design_reference.go) (source: request)
- Verify and return a screen-review repair once when verdict is changes and the candidate tree differs from the pass under review; block with candidate/review_blocked on a second changes submission, without a repair, or outside a screen review (evidence: review/independent.go) (source: request)
- Document the one-time screen-review repair return in spec/prose/03-lifecycle-and-cli.md beside the existing changes blocking rule (evidence: spec/prose/03-lifecycle-and-cli.md) (source: request)
- Detect a screen review using screenReviewGuidance and track the one-time return with ReturnedRepair bool on Session in review/independent.go. (decision: D1, round 1) (constraint: Preserve ReturnedRepair across Session rebuilds in retry and evaluate so a screen review repair is returned at most once.) (evidence: review/independent.go; review/design_reference.go) (source: request)
- Verify and return a screen-review repair once when verdict is changes and the candidate tree differs from the pass under review; block with candidate/review_blocked on a second changes submission, without a repair, or outside a screen review. (decision: D2, round 1) (evidence: review/independent.go) (source: request)
- Document the one-time screen-review repair return in spec/prose/03-lifecycle-and-cli.md beside the existing changes blocking rule. (decision: D3, round 1) (evidence: spec/prose/03-lifecycle-and-cli.md) (source: request)

## Source comparison
- `refs/heads/lab/screen-review-repair-verify` and `c08be252c2cce142c53d8846bfbaeebe920d3b07`: preserved as request provenance.
- `review/independent.go`, `ReturnedRepair`, `Session`: addressed in `correct` controls and checked by acceptance driver.
- `changes` and `review_blocked`: addressed in acceptance scenario and `review/repair_return_test.go`.
- `review/repair_return_test.go`: addressed with unit tests for screen repair return, screen block without repair, and non-screen review.
- `spec/prose/03-lifecycle-and-cli.md`: addressed in `correct` controls.

## Tests
- Screen review repair returned once for verification before blocking: `review/repair_return_test.go` (unit)
- Screen review `changes` without repair blocks immediately without calling verification: `review/repair_return_test.go` (unit)
- Non-screen review with candidate edit and `changes` blocks immediately without calling verification: `review/repair_return_test.go` (unit)
- Screen review repair return end to end through `Independent.Review`: `.kogen/intents/screen-review-repair-verify/acceptance.feature` (scenario)
- Lifecycle specification documents the behavior: `spec/prose/03-lifecycle-and-cli.md` (existing)

## Feasibility
- none
