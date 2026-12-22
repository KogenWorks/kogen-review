# Refuse screen differences nobody accepted

Slug: picture-differences-need-a-recorded-decision
Model: not applicable — one more condition of an existing approval check, one progress line and one text; the review loop and its stages stay as they are
Acceptance:
- .kogen/intents/picture-differences-need-a-recorded-decision/acceptance.feature
- features/steps/picture-differences-need-a-recorded-decision__steps.js
- features/steps/picture-differences-need-a-recorded-decision__driver/main.go

Review can no longer approve a screen while its own comparison row lists a difference from the approved picture, unless the approved Intent accepts that difference in the entry of the picture. This applies to native Review, external Review and `review.Validate`.

This replaces two rules of the Intent review-compares-screen-with-reference: that a complete row with same "no" does not fail the candidate, and that the instruction does not prescribe what counts as a difference.

Changed on purpose, because each approves a difference that nobody accepted:
- `features/steps/review-compares-screen-with-reference__driver/main.go`: its entry for a.png accepts the difference that its scenario "Difference row is accepted and recorded" submits. This package holds the new content; all five scenarios of that Intent stay true as written.
- The case "same no with difference accepted and retained" in `review/design_reference_test.go`: the Build lets its entry accept "Header padding is narrower.".
- The case "Images true validates comparison rows and records difference" in `contract/external_test.go`: the Build lets its entry accept "Button spacing is tighter.".

Unchanged: Intents without the block; a changes verdict, which needs no rows; the fields of a comparison row and the submission tool; all other refusals; the reviewer's general instructions.

## Proof size
A small Go driver runs `review.Independent` and `review.NewExternal` over a scratch Git candidate. No existing step or fixture can observe this: the existing drivers drop the progress lines and cannot give an entry `accepted_differences`.

## Decisions
- An entry of the kogen-design-reference block may carry the optional field accepted_differences, an array of objects with a string difference; an entry without it, or with a value of another form, still counts as declared and accepts nothing (decision: D1, round 1) (constraint: an array that holds any element of another form is a value of another form) (evidence: review/design_reference.go) (source: request)
- An approve verdict on the tree of the pass under review is refused when a comparison row lists a difference that is not equal to a difference of the same entry, and runs of white space count as one space (decision: D2, round 1) (constraint: the refusal has one line per such difference, which names the file, quotes the difference and says to repair it or to submit changes with a blocking finding that names it) (constraint: every row submitted for the file is judged, also a second row for the same file) (constraint: white space at the ends does not count, as in the existing identity of requirements, and letter case does count) (constraint: the rows of an edited tree are judged only after it is verified, as today) (evidence: review/design_reference.go; review/independent.go) (source: request)
- The refusal of an unaccepted difference reaches the reviewer whole and for every such difference, as the refusal of a capture mismatch does, instead of being cut at 300 characters or after ten problems (decision: D3, round 1) (constraint: the shorter cut of the progress display is unchanged) (evidence: review/invalid.go; review/external.go) (source: request)
- When Review accepts an approve verdict, it writes one progress line for each accepted difference, in the form kogen: review 1: accepted difference from a.png: The sentence. with the review number, the file and the sentence filled in (decision: D4, round 1) (constraint: the sentence stands on the one line, with each run of white space as one space) (constraint: an approval that Review returns to the reviewer after verifying an edited tree is not accepted and writes no such line) (constraint: in a review in parts each accepted part writes its lines, as it writes its verdict line) (evidence: review/independent.go; review/external.go) (source: request)
- The instruction sentence that designReferenceMaterialGuidance writes is replaced by the text in the scenario The reviewer is told what a difference means, word for word and on one line (decision: D5, round 1) (constraint: the list of kept acceptance captures after it is unchanged) (evidence: review/design_reference.go; review/material.go) (source: request)

## Source comparison
- Addressed: acceptance items 1 to 5 by the first five scenarios in the same order; each runs with a native and an external reviewer. The string of item 4 is the refused sentence itself, so that reading the string as an accepted difference also fails.
- Addressed: "one line per such difference" by the sixth scenario, because the correction for the reviewer cuts other problems.
- Superseded: from review-compares-screen-with-reference, the approval of a complete row with same "no" whatever it lists, and the instruction to judge the screen against governs without saying what a difference is.

## Tests
- An approval with a difference the entry does not accept is refused with the file and the sentence, for an entry without the field and for one with a plain string: add tests with a scripted reviewer in the contract package (regression)
- With one accepted and one unaccepted difference the refusal quotes only the second: add a test in the contract package (regression)
- An accepted difference with a line break in place of a space is approved, its row is in the record and the progress has its line: add a test in the contract package (integration)
- The material for an Intent with the block contains the new instruction: extend TestDesignReferenceMaterialGuidance (unit)
- An entry with accepted_differences of another form stays declared and accepts nothing: extend TestDesignReferenceDeclarations (unit)
- An unaccepted difference on an edited tree is not refused before the verification and is refused after it, and the returned approval writes no accepted line: add a test beside the repaired-screen tests in the contract package (regression)
- An unaccepted difference longer than the problem cut, or after the tenth problem, reaches the reviewer whole: add a test beside TestCappedProblemsKeepsCaptureMismatchesWhole (unit)
- A changes verdict, Intents without the block and the other comparison-row refusals: TestDesignReferenceValidation (existing)

## Feasibility
- evidence: {"id":"picture-differences-observer","kind":"observer","inputs":[".kogen/intents/picture-differences-need-a-recorded-decision/acceptance.feature","features/steps/picture-differences-need-a-recorded-decision__driver/main.go"],"observers":["features/steps/picture-differences-need-a-recorded-decision__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/picture-differences-need-a-recorded-decision__steps.js --control good","exit":0,"output":"picture-differences observer accepted the refusal and the accepted difference\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/picture-differences-need-a-recorded-decision__steps.js --control bad","exit":1,"output":"native review: the approval must be refused: got approve\n"}]}
