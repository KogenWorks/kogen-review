# Review a package without an acceptance feature

Slug: review-reads-a-package-without-a-feature
Model: not applicable — the change is a stateless choice of one section's text in the review authority
Acceptance:
- .kogen/intents/review-reads-a-package-without-a-feature/acceptance.feature
- features/steps/review-reads-a-package-without-a-feature__steps.js
- features/steps/review-reads-a-package-without-a-feature__driver/probe_test.go.txt

A pure-removal Intent has no `acceptance.feature`, and `MaterialOf` in `review/material.go` fails on the absent file. It must succeed instead, and the body of the acceptance section of the authority must be exactly this line:

    This Intent has no acceptance scenarios: it is a pure removal verified by its one-time proofs.

The Build adds the unit test `TestMaterialWithoutAcceptanceFeature` to the `review` package. It builds material for a candidate with no `acceptance.feature` and finds the line above in the authority, and builds material for a candidate whose feature path cannot be read and gets an error. This command must succeed:

    go test ./review -run '^TestMaterialWithoutAcceptanceFeature$' -v | grep -- '--- PASS: TestMaterialWithoutAcceptanceFeature'

Unit tests stay green.

## Decisions
- Only a file that does not exist counts as absent: MaterialOf decides absence by errors.Is(err, fs.ErrNotExist), and a feature that exists but cannot be read still makes MaterialOf fail (decision: D1, round 1) (evidence: review/material.go) (source: request)
- When the Intent's acceptance.feature does not exist, MaterialOf succeeds, and the body of the acceptance section of the authority is exactly the line: This Intent has no acceptance scenarios: it is a pure removal verified by its one-time proofs. (decision: D2, round 1) (evidence: review/material.go) (source: request)
- With a readable feature the material is unchanged; the check of finding paths does not change, so a path outside the review root, or a link that resolves outside it, is still refused; the command line tool does not change (decision: D3, round 1) (evidence: review/material.go; cmd/kogen-review/main.go) (source: request)

## Source comparison
- Absent feature: `MaterialOf` succeeds with the fixed line (addressed, acceptance scenario and unit test).
- Unreadable feature: `MaterialOf` still fails (addressed, acceptance scenario and unit test).
- Readable feature: material unchanged (addressed, acceptance scenario).
- Finding-path check and `TestValidateAcceptsTheVerdictShapes` in the contract package: stay as they are (not touched).
- Command line tool: not changed, so it still requires the feature.
- Intent k-review-authority-read-failure-named recorded that the feature read stops the review on any error. That no longer holds for an absent file. That Intent is history and is not edited (superseded).

## Proof size
The acceptance uses a small Go driver because no existing step builds review material for an Intent without a feature, and the named unit test does not exist before the Build.

## Tests
- An absent feature gives the fixed line as the acceptance section, and an unreadable feature path fails: add TestMaterialWithoutAcceptanceFeature in the review package (unit)
- Absent, unreadable and readable features through the public MaterialOf: acceptance.feature (scenario)
- A finding path outside the review root is refused: TestValidateAcceptsTheVerdictShapes in the contract package, unchanged (existing)

## Feasibility
- none
