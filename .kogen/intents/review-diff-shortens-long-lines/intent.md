# Shorten long unchanged text in review diffs

Slug: review-diff-shortens-long-lines
Model: not applicable — a stateless rendering of a Git diff
Acceptance:
- .kogen/intents/review-diff-shortens-long-lines/acceptance.feature
- features/steps/review-diff-shortens-long-lines__steps.js
- features/steps/review-diff-shortens-long-lines__driver/main.go

A line diff repeats a changed line whole, once removed and once added. For a file that is one very long line, a change of a few bytes puts the file into the review source twice, and the review is then cut into several sessions. From now on the review source, and the section that returns changes made after delivery (`deliverySection` in `review/independent.go`), show a hunk with a line over 4,096 bytes by its pieces: every removed and every added piece completely, and long unchanged text shortened.

This replaces the line diff only for such hunks, for changed and for renamed paths. Every other hunk stays byte for byte the line diff of today. Added files keep their full text. The rule for generated files, the prompt ceiling and the cutting into parts stay.

## Proof size
A small Go driver makes a candidate in a temporary Git repository, calls `review.MaterialOf`, and on request runs the external review in parts and the native review with an edit after delivery, each with a scripted caller. No existing step can observe this: the existing drivers of `MaterialOf` accept no renamed or deleted path and print neither the parts nor the section about later changes.

## Decisions
- A hunk whose lines are all at most 4,096 bytes, without the sign and the line end, stays byte for byte the line diff, also when another hunk of the same file has a longer line; a hunk with a longer line, changed or not, is shown by its pieces (decision: D1, round 1) (evidence: review/material.go) (source: request)
- The pieces come from git diff --word-diff=porcelain with a word pattern that splits at brackets, commas and semicolons and matches every other byte of a line, spaces included; each piece stands on its own line after a space, a - or a +, and a line with only ~ is a line end (decision: D2, round 1) (evidence: review/material.go) (assumption: in a run with git 2.53.0 this form gave the lines -"k900":900 and +"k900":901, did not mark a joined line and did not print the statement about a missing final newline) (source: request)
- The pieces are used only when they lose nothing: before anything is shortened, both the old and the new text of the hunk, line ends included, are rebuilt from them and equal the text of the line diff; otherwise the hunk stays the line diff (decision: D3, round 1) (evidence: review/material.go) (source: request)
- When the shortened hunk is not smaller than its line diff, the hunk stays the line diff (decision: D4, round 1) (evidence: review/material.go) (source: request)
- Every removed and every added piece is shown completely; unchanged text inside a line keeps at most 200 bytes on each side of a change, cut between characters, and the number of bytes left out stands in its place, as in ...[14990 bytes left out]... (decision: D5, round 1) (evidence: review/material.go) (assumption: a long line without any change in a shortened hunk keeps its first and its last 200 bytes) (source: request)
- The block of a path with a shortened hunk opens, before its diff --git line, with one sentence: Long unchanged text in this diff is shortened and the checkout holds the full text; in a shortened hunk every piece stands on its own line and a line with only ~ is a line end. (decision: D6, round 1) (evidence: review/parts.go) (assumption: the wording, and that the same sentence explains the ~ line) (source: request)
- A final newline that was added or removed is still stated in a shortened hunk, after its pieces, with the side that has none: \ No newline at end of file (removed side), or (added side); without a side when the last line is unchanged (decision: D7, round 1) (evidence: review/material.go) (assumption: the wording of the side) (source: request)
- MaterialOf, the location of each path's block for cutting the source into parts, and deliverySection use one shared function for this text, so a path's block is still found; the added and deleted line counts of a path stay those of the line diff (decision: D8, round 1) (evidence: review/material.go; review/parts.go; review/independent.go) (source: request)

## Source comparison
- Addressed: every acceptance item of the request by a scenario with the request's file names, entries and size bounds. The driver observes `deliverySection` through the native review that sends its text, so the size bound there holds for the whole message.
- Addressed: the values `"k900":900`, `"k900":901`, `-"k900":900`, `+"k900":901`, `// disabled;`, `revoke();`, `-// disabled;`, `-revoke();` and `+// disabled;revoke();` stand unchanged in the scenarios.
- Addressed beyond the listed items, from the need: the removed final newline, the limit of 4,096 bytes, the unchanged other hunk, and the deleted file and the wholly changed line that stay the line diff.
- Omitted: the measured token counts, which are the reason for the change and not a requirement.
- Earlier scenarios made false: none found. No earlier feature or step compares the diff of a line over 4,096 bytes. The separate change review-names-protected-changes-by-their-diff is already in the start commit and stays as it is.

## Tests
- A changed entry, an added space and two far entries of a one-line file are shown by complete pieces with the number of left-out bytes, under the opening sentence: add a table test in package review on a temporary Git repository (integration)
- An added or removed final newline is stated with its side: add cases to that test (integration)
- A renamed path follows the same rule: add a case to that test (integration)
- Joined, split and moved line ends show every changed short line whole, in another hunk and directly after the long line: add cases to that test (integration)
- A hunk of lines up to 4,096 bytes, a deleted file and a wholly changed line stay byte for byte the line diff: add cases to that test (integration)
- The block of a long-line path is located in the source, its hunk ranges are lines of the shown text and its line counts are those of the line diff: add a test of the segments and of an external review in parts (integration)
- The section about changes after delivery shows both pieces and lists every changed path: add a test beside TestTheChangedAfterDeliveryLineNamesTheChangedPaths (integration)
- Short diffs, renames, copies and added texts are unchanged: TestMaterialRenameCopyAndHunkLocations (existing)
- none: no work per record is added to a data store or an external service; the diff of each changed path is already one local Git command, and the request changes only how that text is shown

## Feasibility
- evidence: {"id":"pieces-observer","kind":"observer","inputs":["features/steps/review-diff-shortens-long-lines__steps.js"],"observers":["features/steps/review-diff-shortens-long-lines__steps.js"],"checks":[{"name":"good","command":"\"$KOGEN_NODE\" features/steps/review-diff-shortens-long-lines__steps.js --control good","exit":0,"output":"the pieces are accepted\n"},{"name":"bad","command":"\"$KOGEN_NODE\" features/steps/review-diff-shortens-long-lines__steps.js --control bad","exit":1,"output":"the whole long line of a.js is there\n"}]}
