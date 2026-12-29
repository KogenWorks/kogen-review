# Review allowed protected file edits

Slug: review-allowed-protected-file-edits
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### review-allowed-protected-file-edits
Depends-on: kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80, kogen-verification/db43ba17-6c0d-42b3-b3fd-b81d0ffd2863

### Problem

`kogen-review` still special-cases a retired per-Intent `protected-changes.json` sidecar in `MaterialOf` (hiding its base64 body behind `replacementsNotice`) and has no awareness of Intent-declared `AllowedProtected` edits. Reviewers neither see the approved list of allowed protected files and their reasons in Authority nor receive an explicit rule requiring them to inspect every allowed protected file's diff for scope violations or weakened checks.

### Need

Update `kogen-review` to pin the updated `kogen-coordinator` and `kogen-verification`, retire the `protected-changes.json` notice completely (no legacy path), and deliver allowed protected edits and `ProtectedEditsRule` to every reviewer:

- Update `go.mod` and `go.sum` to pin the new `kogen-coordinator` and `kogen-verification` commits.
- In `review/contract.go`, add `AllowedProtected []project.ProtectedEdit` to `review.Candidate`.
- In `review/material.go`:
  - Remove `replacementsNotice` and the special case that replaced `protected-changes.json` content with a notice.
  - Under `# Protected paths and configured commands` in `Authority`, when `len(in.Candidate.AllowedProtected) > 0`, list each allowed edit as `- <path>: <reason>` under `Allowed protected edits (approved by this Intent; edit only for the stated reason and preserve every check):`.
  - Keep every edited allowed protected file as a normal full diff in `Source` and `Files`.
- In `review/external.go`, subtract `in.Candidate.AllowedProtected` paths from `in.Candidate.Protected` when passing `Protected` to external reviewer hooks so external reviewers can repair defects in allowed protected files while all other protected files stay locked (and `Authority` keeps the full `in.Candidate.Protected` list).
- In `review/policy.go` and `review/parts.go`:
  - Export `ProtectedEditsRule` instructing reviewers to inspect the full diff of every allowed protected file against its stated reason in Authority, confirm no check was removed, skipped, or weakened, and repair or report a blocking finding if the edit exceeds its approved reason or weakens checks; unallowed protected files may never change.
  - Include `ProtectedEditsRule` directly before `SilencingRule` in both `ReviewerInstructions()` (and therefore `Prompt(true)`) and `reviewTaskTail` (both `reviewTask` and `reviewPartsTask`), keeping `review/prompts/reviewer.md` byte-identical and preserving `SilencingRule` directly before `LimitRaises`.
- In `review/policy_test.go`, strip `ProtectedEditsRule` in historical golden hash comparisons and add `TestEveryReviewTextCarriesTheProtectedEditsRule` verifying `ReviewerInstructions()`, `Prompt(true)`, `reviewTask`, and `reviewPartsTask` each include `ProtectedEditsRule` once.
- In `review/material_test.go`, replace `TestMaterialNamesApprovedReplacementsWithoutTheirText` with `TestMaterialListsAllowedProtectedEditsInAuthority` verifying Authority lists `Allowed protected edits` and Source contains the full diff of the edited protected file.
- Update `spec/features/01-material-and-authority.feature`, `spec/prose/01-material-and-authority.md`, `spec/spec_test.go`, and `spec/promise_test.go` for `@MAT-1` so `sh spec/check.sh` tests allowed protected edits instead of `protected-changes.json`.

Unchanged: this repository's own configuration stays untouched; all other material, authority, diff shortening, shared test support detection, screen guidance, and review loop behaviors remain intact; `go build ./...`, `go test ./...`, and `sh spec/check.sh` stay green. Earlier Intents are history.

### Acceptance

Each check fails on main and passes after, run from the repository root.

1. `Candidate.AllowedProtected` and `ProtectedEditsRule` exist, and `replacementsNotice` and `protected-changes.json` handling are removed from `review/` and `spec/`: `! grep -rnE 'replacementsNotice|protected-changes\.json' review/ spec/ && grep -q 'AllowedProtected' review/contract.go && grep -qE '^[[:space:]]*(const[[:space:]]+|var[[:space:]]+)?ProtectedEditsRule[[:space:]]*=' review/policy.go`
2. Both new tests exist and pass cleanly: `grep -qE '^func TestMaterialListsAllowedProtectedEditsInAuthority\(' review/material_test.go && grep -qE '^func TestEveryReviewTextCarriesTheProtectedEditsRule\(' review/policy_test.go && go test -v -count=1 ./review -run '^(TestMaterialListsAllowedProtectedEditsInAuthority|TestEveryReviewTextCarriesTheProtectedEditsRule)$'`


Landed prerequisites:
kogen-coordinator/332a8550-0728-492a-af56-79e79c9cbe80 484851cd2d186af5a6413e496271868371954707
kogen-verification/db43ba17-6c0d-42b3-b3fd-b81d0ffd2863 6d08f7bac6bce2e19716ff52eef8eb105ddcf2db
