# Block committed intent paths in Review

Slug: review-block-committed-intents
Model: not applicable — the check is a stateless inspection of the candidate diff
Acceptance:
- .kogen/intents/review-block-committed-intents/acceptance.feature
- features/steps/review-block-committed-intents__steps.js
- features/steps/review-block-committed-intents__driver/main.go

In `kogen-review`, add a mechanical check that flags any added or modified path under `.kogen/intents/` in the candidate diff as a blocking defect before any model request or executor session runs, naming the offending `.kogen/intents/` path(s). Candidates that do not add or modify a path under `.kogen/intents/` are not blocked. As Kogen moves to living `spec/` as the single committed contract, this prevents new or edited intent packages from being committed through Review.

Existing historical `.kogen/intents/` files are not deleted. Review prompts are not changed, and Review's intent read path is not switched to `.kogen/runs/<slug>/` in this change. No new option, flag, environment variable, or second code path is added.

## Decisions
- Check `m.Files` from `MaterialOf(in)` right after building review material in both `Independent.Review` and `External.Review`, and stop immediately with a blocking `changes` verdict (`candidate/review_blocked`) naming each added or modified `.kogen/intents/` path. (decision: D1, round 1) (constraint: Block added and modified `.kogen/intents/` paths (status `added` or `changed` in `MaterialSet.Files`) with `candidate/review_blocked` before sending any model request or starting any executor session.) (constraint: Each blocking finding sets `path` to the offending `.kogen/intents/` path, `line` to `1`, `severity` to `"blocking"`, and includes the offending path in `message`.) (constraint: Do not block when no `.kogen/intents/` path is added or modified in the candidate diff (including untouched historical `.kogen/intents/` files and deletions).) (constraint: Do not add flags, settings, environment variables, or alternate paths.) (evidence: review/material.go; review/independent.go; review/external.go; review/generated.go) (source: request)
- Keep the change strictly scoped to the mechanical diff check in `review` without editing Review prompts, deleting historical `.kogen/intents/` files, or switching Review's intent read path to `.kogen/runs/<slug>/`. (decision: D2, round 1) (constraint: Leave `review/prompts/reviewer.md`, `review/policy.go`, and golden files unchanged.) (constraint: Do not delete existing historical `.kogen/intents/` files.) (constraint: Do not switch Review's intent read path to `.kogen/runs/<slug>/`.) (evidence: review/policy.go; review/material.go; spec/README.md) (source: request)
- Keep existing tests and `spec/` unchanged because existing fixtures commit `.kogen/intents/` files only in the start commit rather than in the candidate diff, and no existing `spec/prose/` rule is contradicted. (decision: D3, round 1) (constraint: All `go test ./...` and `spec/check.sh` checks must continue to pass without changing existing tests that place intent fixtures in the start commit.) (evidence: contract/helper_test.go; contract/saved_candidate_test.go; review/material_edge_test.go; spec/prose/01-material-and-authority.md; spec/prose/02-verdict-validation.md; spec/prose/03-lifecycle-and-cli.md) (source: request)

## Proof size
A dedicated Go driver (`features/steps/review-block-committed-intents__driver/main.go`) is used because no existing step file runs `review.Independent.Review` or `review.NewExternal` on a synthetic Git candidate diff without modifying the checkout. The four scenarios cover native added, native modified, native clean (with an untouched historical `.kogen/intents/` file), and external added candidates.

## Source comparison
- Addressed: flag any added or modified `.kogen/intents/` path in the candidate diff as a blocking defect in `kogen-review` (D1, all four acceptance scenarios).
- Addressed: name each offending `.kogen/intents/` path in its blocking finding (D1, added/modified/external scenarios).
- Addressed: do not block when no `.kogen/intents/` path is added or modified (D1, clean scenario).
- Addressed: unit/acceptance tests covering both blocked diffs touching `.kogen/intents/` and a clean diff (Tests section and acceptance scenarios).
- Preserved literals: `kogen-review`, `.kogen/intents/`, `spec/`, `.kogen/runs/<slug>/`.
- Out of scope (preserved untouched): do not delete existing historical `.kogen/intents/` files; do not change Review prompts or switch Review's intent read path to `.kogen/runs/<slug>/` (D2).
- Existing principles applied: Kogen principle #2 (simple, one way to do it) and Kogen principle #9 (nothing committed with a failing check).

## Tests
- Added `.kogen/intents/` path blocks native review before any model request and names the offending path: add unit test in `review/committed_intents_test.go` and run `Native review blocks an added intent path` (unit)
- Modified `.kogen/intents/` path blocks native review before any model request and names the offending path: add unit test in `review/committed_intents_test.go` and run `Native review blocks a modified intent path` (unit)
- Clean candidate diff (including untouched historical or deleted `.kogen/intents/` paths) is not blocked: add unit test in `review/committed_intents_test.go` and run `Native review approves a clean candidate without intent path changes` (unit)
- Added `.kogen/intents/` path blocks external review before starting any executor session and names the offending path: add unit test in `review/committed_intents_test.go` and run `External review blocks an added intent path before starting a session` (integration)
- Existing contract tests and living spec stay green: run configured `go-test` and `spec` checks (existing)

## Feasibility
- none
