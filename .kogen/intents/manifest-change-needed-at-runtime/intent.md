# Allow runtime-needed manifest edits in review

Slug: manifest-change-needed-at-runtime
Model: not applicable — the change appends one fixed clause to a prompt constant and adds a test checking it against the manifest set; it adds no state, transition or interacting rule
Acceptance:
- .kogen/intents/manifest-change-needed-at-runtime/acceptance.feature
- features/steps/manifest-change-needed-at-runtime__steps.js
- features/steps/manifest-change-needed-at-runtime__driver/main.go

When review material lists a changed project manifest as shared test support, the reviewer rule currently says to restore the file byte for byte or submit a blocking finding, with no exception for a manifest edit that the candidate's product code needs in order to build or run (for example declaring a language-runtime component so the build includes it). After this change, the reviewer rule carried by the native reviewer instructions (`ReviewerInstructions()`), the one-session external review task (`reviewTask`) and every part task of a review in parts (`reviewPartsTask`) covers this case.

Append one addition to `SharedTestSupportRule` in `review/policy.go` after its last sentence (`A path the Intent names is not an issue.`) with a single space, leaving every existing word and its order untouched. Its fixed opening words are `Manifest needed at run time:` and its exact text is:

`Manifest needed at run time: a listed project manifest (Gemfile, Gemfile.lock, package.json, package-lock.json, go.mod, go.sum, mix.exs, mix.lock, pyproject.toml, requirements.txt) need not be restored when the candidate's product code needs the change to build or run, shown by a check or acceptance scenario that fails once the manifest is restored, and the change adds no third-party dependency; record a note naming the path, the line and what failed without it, and do not block. A manifest change that adds a third-party dependency the Intent does not call for, or that only serves tests (test configuration, test paths, test-only dependencies, aliases that change what the test command runs), is handled as above: restore it, or submit a blocking finding.`

Regenerate `review/testdata/prompts_golden.json` with the existing update test (`go test ./review -update`). Add a unit test in `review/policy_test.go` verifying that the `Manifest needed at run time:` clause of `SharedTestSupportRule` names every manifest in `manifestNames` (`review/material.go`), so adding a manifest to `manifestNames` without adding it to the clause fails `go test ./review`.

Unchanged: the `shared test support changed:` listing line, shared test support path and manifest detection, handling of other manifest changes and non-manifest shared test support files, verdict validation (which already accepts a note on a listed manifest path), and earlier Intent `review-shared-test-support-edit-flagged` (whose scenarios count the unchanged old rule prefix as a substring). No configuration is added.

## Decisions
- Append the exact runtime-manifest clause to SharedTestSupportRule in review/policy.go after its last sentence with a single space, leaving every existing word and its order untouched (decision: D1, round 1) (evidence: review/policy.go; review/parts.go) (source: request)
- Regenerate review/testdata/prompts_golden.json with the existing update test flag after the intended policy change (decision: D2, round 1) (evidence: review/policy_test.go; review/golden_update_test.go; review/testdata/prompts_golden.json) (source: request)
- Add a unit test in review/policy_test.go checking that the runtime-manifest clause of SharedTestSupportRule names every key of manifestNames in review/material.go (decision: D3, round 1) (evidence: review/material.go; review/policy_test.go) (source: request)
- Leave the changed-support listing line, path detection, verdict validation and earlier Intent review-shared-test-support-edit-flagged unchanged, with no new configuration (decision: D4, round 1) (evidence: review/material.go; review/material_test.go; contract/external_test.go; contract/reset_test.go) (source: request)

## Source comparison
- Addressed: exact addition to `SharedTestSupportRule` with fixed opening `Manifest needed at run time:` appended with a single space after `A path the Intent names is not an issue.`, preserving all existing words and order, in `ReviewerInstructions()`, `reviewTask` and `reviewPartsTask` (acceptance scenarios 1–3).
- Addressed: every manifest in `manifestNames` (`Gemfile`, `Gemfile.lock`, `package.json`, `package-lock.json`, `go.mod`, `go.sum`, `mix.exs`, `mix.lock`, `pyproject.toml`, `requirements.txt`) is named in the new sentence and adding an unlisted manifest to `manifestNames` fails `go test ./review` (acceptance scenario 4 and `review/policy_test.go`).
- Addressed: `review/testdata/prompts_golden.json` regenerated with the existing update test (`go test ./review -update`).
- Preserved unchanged as requested: the `shared test support changed:` listing line, path detection, verdict validation of notes on listed manifest paths, other manifest changes and non-manifest shared test support files, and earlier Intent `review-shared-test-support-edit-flagged`.

## Tests
- Native reviewer instructions carry SharedTestSupportRule once with the new runtime-manifest clause after its restore-or-block sentence and after the named-path sentence: acceptance scenario `Native reviewer instructions carry the runtime manifest clause once after the existing sentences` and existing `TestReviewerBatchPromptBytesAndToolSchema` (scenario)
- One-session external review task carries the new runtime-manifest clause once: acceptance scenario `One-session external review task carries the runtime manifest clause once` and existing `TestSharedTestSupportRuleOncePerRoute` (scenario)
- Every part task of a review in parts carries the new runtime-manifest clause once: acceptance scenario `Every part task of a review in parts carries the runtime manifest clause once` and existing `TestSharedTestSupportLineOnceOnResetAndPartsRoutes` (scenario)
- The runtime-manifest clause names every manifest that the changed-support line can list, so adding a manifest to `manifestNames` without adding it to the clause fails a test: add `TestSharedTestSupportRuleNamesEveryManifest` in `review/policy_test.go` and acceptance scenario `The runtime manifest clause names every listed manifest and an unlisted manifest fails the review tests` (unit)
- Recorded native instructions checksum matches the updated rule: regenerate `review/testdata/prompts_golden.json` with `go test ./review -update` and verify with `TestPromptsAreByteEqualToTheElixirFunctions` (existing)

## Proof size
Cucumber steps run in Node.js and cannot reuse another Intent's step files, while `review.ReviewerInstructions()`, `review.SharedTestSupportRule` and `review.NewExternal` are Go APIs. A minimal Go driver (`features/steps/manifest-change-needed-at-runtime__driver/main.go`) is therefore needed to observe the exact native instructions and external one-session and multi-part review tasks.

## Feasibility
- none
