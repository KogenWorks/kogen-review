# Retire studio rules yaml

Slug: retire-studio-rules-yaml
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### retire-studio-rules-yaml

### Problem

Independent Review still calls `rules.Load` on `.kogen/studio-rules.yaml` at the start of every fresh review (`review/knowledge.go`, `review/independent.go`, `review/external.go`), even though no repository uses that file and Studio knowledge is already pinned in `.kogen/local/knowledge/review.md`. When Studio updates a rule mid-Build before Review starts, Review fetches the newer rule live, injects a second conflicting rule block, and overwrites `.kogen/local/studio-rules/` so a subsequent Build resume fails.

### Need

Retire `.kogen/studio-rules.yaml` reading and remove all use of `github.com/KogenAI/kogen-coordinator/rules` from this repository:

- Delete `review/rules.go`.
- Update `review/knowledge.go` so `reviewKnowledge` reads only `.kogen/local/knowledge/review.md` without calling `rules.Load` (dropping its unused `ctx` parameter); absence of `review.md` remains allowed, and other read errors still stop Review before any model request.
- Update `review/independent.go` and `review/external.go` to remove `Session.StudioRules`, `xreview.studioRules`, `ruleProblem`, and the `rules` import and snapshot handling.
- Update `review/policy.go` to remove the optional `rule` property from finding items in `submitReviewDef` and update `review/testdata/defs_golden.json` to match.
- Delete `consumes/kogen-coordinator/rules_test.go`, and update `consumes/kogen-coordinator/README.md` to remove the `rules` prose, the 7 `rules.*` inventory rows, the `rules_test.go` isolation exception note, and update the inventory count from 43 to 36.
- Remove the `## Studio rule snapshot` section from `README.md`, remove the stale scoped-rule citation and missing-permission wording in `contract/README.md` (`external_knowledge_test.go` entry), and remove the live Studio rules server fetch note from `spec/README.md`.
- Remove `TestIndependentReviewAppliesTheStudioRuleSnapshot` from `contract/independent_test.go` and update `contract/external_knowledge_test.go` (`TestExternalReviewKnowledge` and `TestExternalReviewKnowledgeStopsBeforeStart`) to drop `.kogen/studio-rules.yaml` setup, `studioForReview`, the `refused` subtest, and `rule` finding assertions while keeping full coverage of `.kogen/local/knowledge/review.md` (whole, multipart, unreadable, oversized).
- Add contract tests in `contract/knowledge_test.go` and `contract/external_knowledge_test.go` proving that when a repository contains `.kogen/studio-rules.yaml` pointing at a loopback HTTP server (even one returning HTTP 403 or updated rule text), both `Independent.Review` and `External.Review` make zero HTTP requests to it, create no `.kogen/local/studio-rules` cache, deliver rules solely from `.kogen/local/knowledge/review.md` once (neither `shape.md` nor `build.md`), and keep native resume on the saved opening message without re-reading disk or contacting Studio.

Unchanged: `.kogen/local/knowledge/review.md` delivery with the Knowledge for the Review phase heading, omission decision parsing from `.kogen/local/knowledge/review.md`, and all other native, external, multipart, and resume Review behavior. Earlier Intents are history; `go build ./...`, `go vet ./...`, `go test ./...`, and `sh spec/check.sh` stay green.

### Acceptance

Each fails on main and passes after, run from the repository root.

1. One-time removal proof: `test ! -e review/rules.go && test ! -e consumes/kogen-coordinator/rules_test.go && ! grep -rn 'kogen-coordinator/rules' review/ contract/ consumes/ cmd/`
2. Tool schema and documentation no longer expose the retired rule path: `! grep -q '"rule":' review/testdata/defs_golden.json && ! grep -q '## Studio rule snapshot' README.md && ! grep -q 'rules\.Load\|rules_test\.go' consumes/kogen-coordinator/README.md && ! grep -q 'scoped rule citations' contract/README.md && ! grep -q 'live Studio rules server fetches' spec/README.md`
3. When a checkout contains `.kogen/studio-rules.yaml` pointing at a loopback HTTP server returning HTTP 403 and `.kogen/local/knowledge/review.md` holds rule text `r1`, both `Independent.Review` (including native resume) and `External.Review` (whole and multipart) succeed with zero HTTP requests to the loopback server, write no `.kogen/local/studio-rules` cache, and deliver `r1` once from `.kogen/local/knowledge/review.md`.
