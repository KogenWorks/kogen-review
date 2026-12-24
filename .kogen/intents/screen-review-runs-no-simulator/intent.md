# Tell screen reviews to run no simulator

Slug: screen-review-runs-no-simulator
Model: not applicable — the change adds fixed text to the task of one kind of review and has no state
Acceptance:
- .kogen/intents/screen-review-runs-no-simulator/acceptance.feature
- features/steps/screen-review-runs-no-simulator__steps.js
- features/steps/screen-review-runs-no-simulator__driver/main.go

On a screen change the reviewer starts the simulator and runs acceptance scenarios and Xcode commands of its own, although it is given a green verification pass with the captures. Lab `halcyon-screen-in-10-min-20261224`: a reviewer that only read the picture, the capture and the difference of the change ran nothing and refused 8 of 8 planted visual faults.

The task of a screen review must carry the block below, for the built-in and for an external reviewer. A screen review is decided from the Intent's `kogen-design-reference` block and the checkout's executable `scripts/screen`.

```text
# Screen review
The verification pass you were given ran the acceptance scenarios and the checks and kept the captures. Judge the screen from the approved picture, the kept capture and the source. Run no acceptance scenario, no UI test, no simulator command and no full test suite. Cite the passed scenario or the source as evidence. After a repair, verification runs outside this review.
```

## Decisions
- A screen review is a review of an Intent with a `kogen-design-reference` block in a project whose checkout holds an executable file `scripts/screen`, decided from those two facts only: the Intent has the block when `designReferenceDeclarations` reads at least one entry, and the file is a regular file with an execute bit in the candidate's working checkout, tracked or not. (decision: D1, round 1) (evidence: review/design_reference.go) (source: request)
- The screen review block is part of the authority that `MaterialOf` makes, so the built-in reviewer's opening and every external session's stable brief, in one prompt or in parts, carry it once, while the source, the reviewer instructions and `submit_review` stay as they are. (decision: D2, round 1) (evidence: review/material.go; review/external.go; review/parts.go) (source: request)
- Every other review gets the same task byte for byte. (source: request)
- The verdict rules stay: the picture comparison rows, evidence per requirement, the reviewer's own repairs and the verification of a repaired tree. (source: request)
- The change is the task text only: no tool or command of the reviewer is removed or refused, and no setting is added. (source: request)
- This gives up the reviewer's own probes of the running app: behaviour that no scenario or unit test covers is judged by reading the code. (source: request)
- Earlier Intents are history and the unit tests stay green. (source: request)

## Source comparison
- Problem (the reviewer runs the simulator, scenarios and Xcode commands on screen changes): addressed by the block; the audit counts are background only.
- Lab `halcyon-screen-in-10-min-20261224`: background, kept in the prose above.
- Definition of a screen review by `kogen-design-reference` and `scripts/screen`: decision D1.
- The verbatim task block, for the built-in and for an external reviewer: the fenced text above, decision D2 and both scenarios.
- Every other review unchanged byte for byte: the second Then step of both scenarios.
- Verdict rules, the given-up probes, earlier Intents and unit tests: the Decisions above.
- Acceptance items 1 and 2: one scenario each.

## Proof size
No existing step or fixture records the task a reviewer is given for a project with or without `scripts/screen`, so one small driver program with a stand-in reviewer for each of the two routes records it for made-up projects.

## Tests
- The task of a screen review given to the built-in reviewer holds the block: the built-in scenario of acceptance.feature (scenario)
- The task of a screen review given to an external reviewer holds the block, in one prompt and in parts: the external scenario of acceptance.feature (scenario)
- Every other review gets the same task: both scenarios compare the tasks of projects without the reference block or without an executable script (scenario)
- The reviewer instructions and `submit_review` definition do not change: the recorded prompt tests of the review package (existing)

## Feasibility
- none
