# Emit review_account event on Independent.Review

Slug: review-account-is-recorded
Model: not applicable — emitting review_account is a single-point output of the Account already computed when Independent.Review returns, with no interacting state transitions
Acceptance:
- .kogen/intents/review-account-is-recorded/acceptance.feature
- features/steps/review-account-is-recorded__steps.js
- features/steps/review-account-is-recorded__driver/main.go

Every return of `Independent.Review` — approved, changes, invalid, or error — emits one `review_account` event through `Env.Event`, built from the `Account` that `Independent.Review` already computes on return (`res.Account`). No figure is recomputed and no model request is made.

The emitted event is a `map[string]any` with `"event": "review_account"` and these fields, each carrying the exact content and JSON field names that `Account` already defines (`review/contract.go`):
- `review`: the review number (`Input.Number`)
- `spend`: the existing `Account.Review` (`Spend`)
- `attempt`: `Account.Attempt` (`Spend`)
- `share`: `Account.Share` (`Share`)
- `repair_rounds`: `Account.RepairRounds`
- `effect`: `Account.Effect` (`Effect`)

`review-<n>.json` is unchanged in content and write time (still omitted on invalid or error returns). The `review` event, verdicts, findings and their `severity`, `Result` and `Result.Account`, repair caps, `Independent.Resume`, `External.Review`, and the standalone `cmd/kogen-review` binary (whose `Env.Event` stays a no-op) are unchanged.

## Decisions
- Every return of Independent.Review (approved, changes, invalid, or error) emits one review_account event through Env.Event with review, spend, attempt, share, repair_rounds, and effect built directly from the Account already computed on return. (decision: D1, round 1) (evidence: review/independent.go; review/account.go; review/contract.go) (source: request)
- The review_account event uses the exact JSON field names and values of Account (Account.Review as spend, plus attempt, share, repair_rounds, and effect) without recomputing any figure or making any model request. (decision: D2, round 1) (evidence: review/account.go; review/contract.go) (source: request)
- review-<n>.json, the review event, verdicts, findings and severity, Result and Result.Account, repair caps, and the standalone cmd/kogen-review binary (whose Env.Event is a no-op) remain unchanged. (decision: D3, round 1) (evidence: review/independent.go; cmd/kogen-review/main.go; contract/independent_test.go) (source: request)
- No earlier Intent acceptance scenario is broken by adding review_account to Env.Event; Independent.Resume and External.Review are outside this request's scope and remain unchanged. (decision: D4, round 1) (evidence: .kogen/intents/k-review-cost-and-effect-record/intent.md; review/independent.go) (source: request)

## Source comparison
- Emit one `review_account` event on every return of `Independent.Review` (approved, changes, invalid, error) with `review`, `spend` (`Account.Review`), `attempt`, `share`, `repair_rounds`, and `effect`: addressed by D1, D2, and all five scenarios in `.kogen/intents/review-account-is-recorded/acceptance.feature`.
- Built from the already-computed `Account` with no recomputation and no extra request (`spend.requests` equals scripted request count and `spend.wall_ms` equals `Result.Account.Review.WallMS`): addressed by D1, D2, and verified in every scenario.
- `review-<n>.json` unchanged in content and write time, `review` event, verdicts, findings/severity, `Result`/`Account`, repair caps, and standalone `cmd/kogen-review` no-op `Event` unchanged: addressed by D3, the approval and invalid/error scenarios, and the existing contract and package tests.
- Go test in `review/` running `Independent.Review` with a scripted conversation and capturing `Env` covering repair approval, spend equality, invalid verdict, error stop, and two reviews in one run: addressed in `## Tests`.
- Omitted (not requested): `Independent.Resume` and `External.Review` event emission (D4).

## Proof size
`review.Independent.Review` is a Go library entry point exercised by Cucumber JS steps, and each Intent owns its own prefixed steps without reusing another Intent's step files. A small Go driver (`features/steps/review-account-is-recorded__driver/main.go`) is therefore required to run `review.Independent{}.Review` against a temporary Git checkout with a capturing `Env` and print the observed results and events as JSON.

## Tests
- An approval after one repair round editing two files emits one `review_account` event with matching review number, repair rounds, file/line diff effect, spend, attempt, and share, while keeping `review` event and `review-<n>.json` unchanged: add Go test in `review/` and run scenario "An approval after one repair round emits one review_account event with its spend and effect" (integration)
- A blocking changes verdict emits one `review_account` event with blocker effect matching `Result.Account`: add Go test in `review/` and run scenario "A blocking changes verdict emits one review_account event with its blocker effect" (integration)
- An invalid verdict without `review-<n>.json` still emits one `review_account` event with its spend matching `Result.Account`: add Go test in `review/` and run scenario "A review ended by an invalid verdict emits one review_account event without review-1.json" (integration)
- A review stopped by an error emits one `review_account` event with spend and effect so far: add Go test in `review/` and run scenario "A review stopped by an error emits one review_account event with spend and effect so far" (integration)
- Two reviews in one run emit two `review_account` events numbered sequentially with matching accounts: add Go test in `review/` and run scenario "Two reviews in one run emit two review_account events numbered 1 and 2" (integration)
- Verdicts, findings, `review` events, `review-<n>.json`, `Result.Account`, repair caps, and `cmd/kogen-review` remain unchanged: existing `go test ./...` suite including `contract/` and `cmd/kogen-review` passes unchanged (existing)

## Feasibility
- evidence: {"id":"review-account-observer","kind":"observer","inputs":[".kogen/intents/review-account-is-recorded/acceptance.feature","features/steps/review-account-is-recorded__driver/main.go"],"observers":["features/steps/review-account-is-recorded__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/review-account-is-recorded__steps.js --control good","exit":0,"output":"observer controls passed\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/review-account-is-recorded__steps.js --control bad","exit":1,"output":"rejected the review without a review_account event\n"}]}
