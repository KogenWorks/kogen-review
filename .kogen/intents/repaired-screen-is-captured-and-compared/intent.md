# Compare a repaired screen with its new capture

Slug: repaired-screen-is-captured-and-compared
Model: not applicable — the review loop and its stages stay as they are; one approval check moves behind the existing verification and texts gain content
Acceptance:
- .kogen/intents/repaired-screen-is-captured-and-compared/acceptance.feature
- features/steps/repaired-screen-is-captured-and-compared__steps.js
- features/steps/repaired-screen-is-captured-and-compared__driver/main.go

A reviewer that repairs a screen can approve it. For an Intent with a `kogen-design-reference` block, Review verifies an edited tree before it judges comparison rows, returns the new captures to the same reviewer, and accepts the approval only with rows for those captures. This applies to native and external Review and to every part of a review in parts.

This replaces one rule of the Intent review-compares-screen-with-reference: on an edited tree an approval is no longer refused for a missing or stale capture before the verification. All scenarios of that Intent stay true, and its files stay as they are.

Unchanged:
- Intents without a design-reference block get the same verdicts and the same texts. A native reviewer's approval of its own edits still ends such a review after one green verification.
- A capture whose tree differs from the tree of its own pass is refused as stale. A missing capture is refused when the candidate is unedited.
- The number of refused verdicts and rounds a review may use.

The Build adds a Go test for each case below to the `contract` package, with a scripted reviewer. The first pass keeps `a.png` with one path, hash and tree; the pass the scripted verification returns for the edited tree keeps `a.png` with another path, hash and tree.

## Proof size
A small Go driver runs `review.Independent` and `review.NewExternal` over a scratch Git candidate. No existing step or fixture can observe this: the driver of review-compares-screen-with-reference fails on any verification and submits the same arguments in every round.

## Decisions
- An approve verdict on a tree that differs from the tree of the pass under review is not refused because of its comparison rows or its captures; Review verifies the tree first, and all other refusals apply as today (decision: D1, round 1) (constraint: on an edited tree no check of the design_references argument, of a kept capture or of an image opened with view_image refuses the approval) (constraint: when the tree equals the tree of the pass under review every current check applies, so a missing capture and a capture of another tree than its own pass stay refused) (evidence: review/design_reference.go; review/independent.go) (source: request)
- No such approval ends the review, also when the reviewer has already seen the edited contents, and the review ends with approve only after comparison rows were checked against the captures of the pass that verified the approved tree (decision: D2, round 1) (constraint: for an Intent with a design-reference block, an approval that made Review run a verification goes back to the same reviewer even when that pass is green) (constraint: this includes a resumed approval whose verification was interrupted) (constraint: open limit beside the guarantee: the existing repair-round, repeated-failure and executor-round stops are unchanged and can still stop a review) (evidence: review/independent.go; review/external.go) (source: request)
- When Review returns a newly verified tree to the reviewer, the text contains the design-reference instruction and the list of kept captures of the new pass, as designReferenceMaterialGuidance writes them, and the answer to an accepted refresh request contains them too (decision: D3, round 1) (constraint: this covers the return after an approval, green or failed, the reopening of a blocked native review and both answers of an accepted refresh request) (constraint: the output cut of the refresh answer applies to the verification results only, never to the captures) (evidence: review/independent.go; review/design_reference.go) (source: request)
- A refusal because of a wrong capture hash or a wrong capture tree names the path, the SHA-256 and the tree of the kept capture (decision: D4, round 1) (constraint: these refusals reach an external reviewer whole and all of them, as the changes-without-blocking diagnostic does, instead of being cut at 300 characters or after ten problems) (constraint: the refusal of a stale capture keeps its text) (evidence: review/design_reference.go; review/invalid.go) (source: request)

## Source comparison
- Addressed: Need 1 and acceptance items 1 to 3 by the three external repair scenarios; Need 2 and item 4 by the native repair scenario; Need 3 by the first external scenario and the refresh scenario; Need 4 and item 5 by the two scenarios on an unedited candidate.
- Superseded: the refusal of an approval on an edited tree for a missing or stale capture, from review-compares-screen-with-reference.
- Addressed without its own scenario: a later part of a review in parts carries the capture list of the first pass and is served by the same refusal text.

## Tests
- An external approval of an edited tree is verified once and the next text names the new capture; a row for the new capture then ends the review with approve and is recorded; the old hash with the new tree is refused with the new path and hash: add tests in the contract package (regression)
- A native approval of its own edits returns the new path, hash and tree in the next request and does not end the review: add a test in the contract package (regression)
- A wrong capture hash on an unedited candidate is refused with the path of the kept capture: add a test in the contract package (regression)
- The answer to an accepted refresh request and the reopening of a blocked review contain the instruction and the new captures: add tests in the contract package (integration)
- A capture mismatch longer than the external problem cut, or after the tenth problem, reaches the reviewer whole: add a unit test beside the existing cut tests in the review package (unit)
- Stale capture of its own pass, missing capture on an unedited candidate and the other comparison-row refusals: TestDesignReferenceValidation (existing)
- Intents without a design-reference block keep their verdicts and texts: TestIndependentApprovalOfAnUnverifiedTreeIsVerifiedFirst and the other contract tests (existing)

## Feasibility
- evidence: {"id":"repaired-screen-observer","kind":"observer","inputs":[".kogen/intents/repaired-screen-is-captured-and-compared/acceptance.feature","features/steps/repaired-screen-is-captured-and-compared__driver/main.go"],"observers":["features/steps/repaired-screen-is-captured-and-compared__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/repaired-screen-is-captured-and-compared__steps.js --control good","exit":0,"output":"repaired-screen observer accepted the new capture\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/repaired-screen-is-captured-and-compared__steps.js --control bad","exit":1,"output":"the text to the reviewer must contain the path of the capture\n"}]}
