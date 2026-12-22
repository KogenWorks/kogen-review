# Name approved replacements without their text

Slug: review-names-protected-changes-by-their-diff
Model: not applicable — one more case in a stateless rendering of a Git change
Acceptance:
- .kogen/intents/review-names-protected-changes-by-their-diff/acceptance.feature
- features/steps/review-names-protected-changes-by-their-diff__steps.js
- features/steps/review-names-protected-changes-by-their-diff__driver/main.go

An Intent that replaces protected files carries `protected-changes.json` in its own folder: every replaced file whole, before and after, in base64. `MaterialOf` puts that text into the review source, although the diff of each replaced file already shows the same change in readable form. From now on the review source names this file on its heading line and says why its text is not there. The file stays in the checkout, where the reviewer can read it.

This replaces the full text of that one file in the source and in the returned texts, for the source of one prompt and for the source of a review in parts. The diffs of the replaced files, all other added files, the authority, the reviewer's instructions, the prompt ceiling and the cutting into parts stay as they are.

## Proof size
A small Go driver makes a candidate in a temporary Git repository and prints what `review.MaterialOf` returns. No existing step can observe this: the existing drivers of `MaterialOf` give it no protected baseline and print neither the changed files nor the returned texts.

## Decisions
- The heading of the file stays with path and mode, and on the same line follows, word for word: it holds approved replacements of protected files; Kogen holds each replaced file to exactly these bytes, so the diff of that file is the change; the checkout holds this file (decision: D1, round 1) (evidence: review/material.go; review/generated.go) (source: request)
- The text is left out only for the added protected-changes.json in the folder of the Intent under review, and only when that path is part of the protected baseline the review is given, Candidate.Protected; a file of the same name anywhere else, or one that is not protected, keeps its full text (decision: D2, round 1) (evidence: review/material.go; review/contract.go) (source: request)
- The list of changed paths keeps the file as added with its byte count and SHA-256, while the texts returned with the source do not hold it (decision: D3, round 1) (constraint: this covers Texts and PartsTexts) (evidence: review/material.go; review/parts.go) (source: request)
- A protected-changes.json that the start commit already holds is not an added file and keeps its diff as today (decision: D4, round 1) (evidence: review/material.go) (assumption: the request describes only the file that the candidate adds) (source: request)

## Source comparison
- Addressed: the five acceptance items of the request by the five scenarios in the same order, with the request's Intent sort-names, its paths and its values `-one` and `+two`.
- Addressed: the other added files of the third scenario are in the protected baseline too, so that a rule for every protected file, or for every file of that name, fails.
- Omitted: the measured token counts, which are the reason for the change and not a requirement. The separate request that shortens long lines is not part of this change.
- Earlier scenarios made false: none. No earlier feature, step or helper gives a review such a replacement file.

## Tests
- The Intent's own protected file is named with the sentence and without its base64 text, and the diff of the replaced file stays: add a test in review/material_test.go on a temporary Git repository (integration)
- A replaced file of 60,000 bytes with one changed line gives a source under 2,000 bytes: add a case to that test (integration)
- A file of the same name in another Intent and an ordinary added file keep their full text: add a case to that test (integration)
- The Intent's file missing from the protected baseline keeps its full text: add a case to that test (integration)
- The changed files still list the file as added with byte count and hash, and the returned texts do not hold it: add a case to that test (integration)
- Diffs, renames, copies and other added texts are unchanged: TestMaterialRenameCopyAndHunkLocations (existing)

## Feasibility
- evidence: {"id":"named-form-observer","kind":"observer","inputs":["features/steps/review-names-protected-changes-by-their-diff__steps.js"],"observers":["features/steps/review-names-protected-changes-by-their-diff__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/review-names-protected-changes-by-their-diff__steps.js --control good","exit":0,"output":"the named form is accepted\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/review-names-protected-changes-by-their-diff__steps.js --control bad","exit":1,"output":"the source holds the base64 of the old file\n"}]}
