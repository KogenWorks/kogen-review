# Review request Intents with lean authority

Slug: review-a-request-without-readme-or-testing-rules
Model: not applicable — pure classification of Intent text and deterministic review material and brief construction with no state machine
Acceptance:
- .kogen/intents/review-a-request-without-readme-or-testing-rules/acceptance.feature
- features/steps/review-a-request-without-readme-or-testing-rules__steps.js
- features/steps/review-a-request-without-readme-or-testing-rules__driver/main.go

Review authority for a request Intent omits project instructions (`# Project instructions (README.md)`), testing rules (`# Testing rules (docs/testing-rules.md)`), and the `# acceptance.feature` section when `acceptance.feature` is absent (instead of emitting the pure-removal notice). Quoted `kogen-design-reference` and `kogen-locked-copy` fences inside a request Intent declare nothing, and external reviews mark every measured and started `executor.Brief` with `Lean: true`. Every other Intent keeps its existing authority (including README, testing rules, the pure-removal notice when `acceptance.feature` is absent, and design-reference / locked-copy declarations) and `Brief.Lean: false`. Update `go.mod` and `go.sum` with `go get` for `github.com/KogenAI/kogen-executor` at the tip of its `main` branch so they pin landed commit `c8650ee652c84994cdba1b6b3c047005eef0c760`.

## Decisions
- Pin github.com/KogenAI/kogen-executor in go.mod and go.sum to the landed prerequisite commit c8650ee652c84994cdba1b6b3c047005eef0c760 (decision: D1, round 1) (constraint: Run go get for github.com/KogenAI/kogen-executor at the tip of its main branch so go.mod and go.sum pin the landed commit) (evidence: go.mod; go.sum) (assumption: Commit c8650ee652c84994cdba1b6b3c047005eef0c760 resolves to v0.0.0-20261226040720-c8650ee652c8 with Brief.Lean bool) (source: request)
- Export review.IsRequestIntent(text string) bool returning true only when text has the exact line "Model: not applicable — the request is the whole contract" before its first second-level heading and has a "## Request" section (decision: D2, round 1) (constraint: Normalize CRLF before line scanning and require the Model line before the first "## " heading) (evidence: review/material.go) (source: request)
- For a request Intent, MaterialOf omits the project instructions and testing rules sections and omits the acceptance section when acceptance.feature is absent, and designReferenceDeclarations and lockedCopyDeclarations return nil; every other Intent keeps its existing authority including the pure-removal notice and fence declarations (decision: D3, round 1) (constraint: When acceptance.feature exists on disk, include it; when it exists but cannot be read, still return the read error) (evidence: review/material.go; review/design_reference.go; review/locked_copy.go; review/material_edge_test.go) (source: request)
- External review sets executor.Brief.Lean to review.IsRequestIntent(in.Intent.Text) on every measured and started brief in both single-session and multi-part reviews (decision: D4, round 1) (constraint: Keep Brief.Lean false for every non-request Intent) (evidence: review/external.go; consumes/kogen-executor/api_test.go) (source: request)

## Source comparison
- Source commit reference (`lab/tiny-kogen-20261225`, commit `ef539cd6e2a29846938c65742ea60a11251b6e8d`): not present in this checkout; all behavioral requirements are stated explicitly in this Intent and verified by its acceptance scenarios and unit tests.
- Prerequisite pin (`Depends-on: kogen-executor/4cc0a0a4-1c23-4f23-b0c8-96cb042c02b6`, landed commit `c8650ee652c84994cdba1b6b3c047005eef0c760`): addressed by D1 (`go.mod` and `go.sum` pin `github.com/KogenAI/kogen-executor`).
- `IsRequestIntent` rule (`Model: not applicable — the request is the whole contract` before the first second-level heading, and a `## Request` section): addressed by D2 and scenario `Request Intent detection`.
- Request Intent authority (no project instructions, no testing rules, no acceptance section when no feature file, quoted `kogen-design-reference` and `kogen-locked-copy` fences declare nothing, lean session brief): addressed by D3, D4, and scenarios 2, 4, and 5.
- Non-request Intent preservation (authority unchanged including pure-removal sentence, brief not lean): addressed by D3, D4, and scenarios 3, 4, and 5.
- Request acceptance command preserved verbatim for Build verification: `test "$(go test ./review -run '^TestAuthorityOfARequestIntentWithoutAcceptanceFeature$|^TestAuthorityOfAModelIntentKeepsReadmeAndTestingRules$|^TestRequestIntentIgnoresQuotedDesignReferenceAndLockedCopy$' -v | grep -c '^--- PASS')" -eq 3`

## Proof size
`review.IsRequestIntent`, `review.MaterialOf`, `review.Validate`, and `review.External.Review` are Go library APIs not exposed by any existing CLI or step file in this repository. A single small Go driver (`features/steps/review-a-request-without-readme-or-testing-rules__driver/main.go`, tagged `acceptance_driver`) invokes those APIs directly against temporary Git repositories and a fake executor so five focused scenarios cover every requested rule.

## Tests
- Request Intent authority omits project instructions, testing rules, and absent acceptance section: TestAuthorityOfARequestIntentWithoutAcceptanceFeature (unit)
- Non-request Intent authority retains README, testing rules, and pure-removal notice: TestAuthorityOfAModelIntentKeepsReadmeAndTestingRules (unit)
- Quoted kogen-design-reference and kogen-locked-copy fences declare nothing in a request Intent: TestRequestIntentIgnoresQuotedDesignReferenceAndLockedCopy (unit)
- IsRequestIntent requires the exact Model line before the first second-level heading and a Request section: TestIsRequestIntent (unit)
- External review sets Brief.Lean to true for a request Intent and false otherwise: TestExternalReviewSetsLeanBriefForRequestIntent (integration)
- Pin executor.Brief.Lean in the kogen-executor consumes API check: consumes/kogen-executor/api_test.go (existing)

## Feasibility
- none
