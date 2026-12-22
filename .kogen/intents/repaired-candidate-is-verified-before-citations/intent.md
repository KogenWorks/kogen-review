# Verify a repaired candidate before its citations

Slug: repaired-candidate-is-verified-before-citations
Model: not applicable — the review loop and its stages stay as they are; one refusal moves behind the verification that already exists
Acceptance:
- .kogen/intents/repaired-candidate-is-verified-before-citations/acceptance.feature
- features/steps/repaired-candidate-is-verified-before-citations__steps.js
- features/steps/repaired-candidate-is-verified-before-citations__driver/driver_test.go.txt

When an external reviewer repairs the candidate and approves it, its approval can only cite acceptance results from before the repair, because only Kogen runs the acceptance scenarios. Kogen refuses that approval today and asks again before it verifies the repaired tree. After this change Review verifies the repaired tree first, returns the results to the same reviewer and judges the next verdict on the new pass. A repair approved with such a citation then takes two Review rounds.

This replaces one rule of the Intent k-review-unrun-evidence-not-met, for external reviews only: the refusal of a cited scenario whose result is of an older tree. The scenarios of that Intent use the native reviewer and stay true, and its files stay as they are. The change follows the rule that the Intent repaired-screen-is-captured-and-compared set for design comparison rows.

Unchanged:
- Native reviews.
- Every citation on an unedited candidate.
- Citations of probes and of configured checks.
- The refusals of design comparison rows.
- The number of refused verdicts and rounds a review may use.

The Build adds the Go tests listed below to the `contract` package, with a scripted external reviewer (`review.NewExternal`, `fakeExecutor`), no model and no network. The pass under review has the scenario `S` passed; the reviewer changes `app.txt` in its first round and then approves with one requirement that cites `S`. It also updates the `validate-evidence` and `external-requirements` items of `contract/README.md` and the comments in `review/independent.go` that state the replaced rule.

## Proof size
A small Go driver runs one scripted review inside the `contract` test package, laid over it with `go test -c -overlay`, so it reuses that package's candidate, Env and executor fixtures. No existing step can observe this behavior: the drivers of earlier Intents give no acceptance scenarios to an external review whose candidate is repaired.

## Decisions
- In an external review, an approval of a tree that differs from the tree of the pass under review is not refused because a cited acceptance scenario has its result on the older tree; Review verifies the changed tree first, as evaluate does today (decision: D1, round 1) (constraint: this holds whatever status the scenario has on the older tree, so a second repair after a failed verification is verified too) (constraint: every other refusal of that approval applies as today, including a pass under review that has no acceptance result) (evidence: review/independent.go; review/external.go) (source: request)
- The approval of the changed tree still never ends the review; after the verification the same reviewer gets the results and submits again, and that verdict is judged against the new pass with every current check (decision: D2, round 1) (constraint: an approval that cites a scenario which failed in the new pass is refused because it failed on the current tree) (evidence: review/independent.go; review/external.go) (source: request)
- A citation that names no scenario, or an ambiguous one, stays refused at once, also on a changed tree (decision: D3, round 1) (constraint: the scenarios of the pass under review decide whether a citation names one, and the refusal comes before any verification) (evidence: review/independent.go) (source: request)
- A native reviewer that cites an older tree's scenario is refused as before, with the same text (decision: D4, round 1) (evidence: review/independent.go; contract/validate_test.go) (source: request)

## Source comparison
- Addressed: Need 1 and acceptance items 1 and 2 by the first scenario; Need 2 and acceptance item 3 by the first and second scenarios; Need 3 by the fourth scenario; the kept native refusal by the fifth.
- Addressed: a second repair after a failed verification, which Need 1 covers and the request does not list as an example, by the third scenario.
- Superseded: for external reviews, the refusal of a cited scenario whose result is of an older tree, from k-review-unrun-evidence-not-met.
- Omitted: the recorded costs and replay figures of the request; they are the reason for the change, not a requirement.

## Tests
- An external approval of a changed tree that cites `S` is verified once and the review ends with approve after exactly 2 reviewer rounds, with no message that begins with `Not a valid verdict`: add a test in the contract package (regression)
- After a red verification with `S` failed, the second message carries the results of that verification and does not contain `whose result is of tree`; a further approval of that tree citing `S` is refused because `S` failed on the current tree: add a test in the contract package (regression)
- A second repair after a red verification is verified although `S` failed in the pass under review: add a test in the contract package (regression)
- An external approval of a changed tree that cites a scenario name that does not exist, or an ambiguous one, is refused before any verification: add a test in the contract package (integration)
- A native reviewer that cites an older tree's scenario is refused as before: TestValidateJudgesRequirementEvidenceOnTheCurrentTree (existing)

## Feasibility
- evidence: {"id":"repaired-candidate-observer","kind":"observer","inputs":[".kogen/intents/repaired-candidate-is-verified-before-citations/acceptance.feature","features/steps/repaired-candidate-is-verified-before-citations__driver/driver_test.go.txt"],"observers":["features/steps/repaired-candidate-is-verified-before-citations__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/repaired-candidate-is-verified-before-citations__steps.js --control good","exit":0,"output":"repaired-candidate observer accepted the verified repair\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/repaired-candidate-is-verified-before-citations__steps.js --control bad","exit":1,"output":"no message to the reviewer may begin with Not a valid verdict\n"}]}
