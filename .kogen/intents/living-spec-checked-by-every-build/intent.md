# Add a living review spec checked by every Build

Slug: living-spec-checked-by-every-build
Model: not applicable — the change adds a specification and a configured check, with no new product state
Acceptance:
- .kogen/intents/living-spec-checked-by-every-build/acceptance.feature
- features/steps/living-spec-checked-by-every-build__steps.js
- features/steps/living-spec-checked-by-every-build__driver/main.go

Intent scenarios are not run again on later Builds, and this repository has no living behavioral specification under `spec/` and no `spec` check, so a later Build can break a promise unnoticed. Add the `spec/` specification of `review` and `cmd/kogen-review`, checked by `sh spec/check.sh` as the configured check `spec`. Review behavior, existing unit and contract tests, and every existing configured check stay unchanged.

## How to deliver

Fetch branch `lab/living-spec` of this repository. It holds a single commit with tree `e7425d57177b2fff6336ec4435abc2b2c0f46647`. Apply that commit's files under `spec/` to the working tree, uncommitted, for example `git fetch origin lab/living-spec`, confirm `git rev-parse 'FETCH_HEAD^{tree}'`, then `git restore --source=FETCH_HEAD --worktree -- spec`. `.kogen/project.yaml` changes only through `.kogen/intents/living-spec-checked-by-every-build/protected-changes.json`, a JSON array of `path`, `before`, `after` entries. If the branch is not reachable, write the folder so that everything below still holds.

## What must be true

- `spec/README.md` maps `review` and `cmd/kogen-review`, the `spec/` layout (`spec/prose`, `spec/features`, the runner, `spec/check.sh`) and `sh spec/check.sh`. It explains why no separate Quint model runs: `contract/testdata/quint/review_replay.qnt` is already replayed by `TestQuintReplay` in the `go-test` check, which runs `go test ./...`, and the Gherkin scenarios verify the stated invariants directly.
- Three prose files, `spec/prose/01-material-and-authority.md`, `spec/prose/02-verdict-validation.md` and `spec/prose/03-lifecycle-and-cli.md`, where every `@` ID names a scenario.
- 23 Gherkin scenarios in `spec/features/`, one feature file per prose file: `@MAT-1`..`@MAT-7`, `@VAL-1`..`@VAL-8`, `@LIF-1`..`@LIF-8`. Each ID is a tag line above its `  Scenario:` line.
- A Go runner tagged `//go:build spec` and an executable `spec/check.sh`, mode 0755, that vets `./spec`, builds `cmd/kogen-review` and the spec test binary under `TMPDIR`, and runs all 23 scenarios offline with `-test.count=1`. It fails on a parse error, a scenario without `Then`, an unbound step, an unused binding, or a broken assertion.
- No new Go module dependencies, no changes outside `spec/` and `.kogen/project.yaml`, and no comments, docstrings, or TODOs in Go code beyond the `//go:build spec` line.

Scenario topics, needed only when the branch cannot be read:

- MAT: 1 catalog, diffs, added texts and the protected-changes notice; 2 lean authority of request Intents; 3 pure-removal notice and unreadable acceptance; 4 long diff lines shortened; 5 shared test support flag; 6 screen review guidance; 7 native review delivers `.kogen/local/knowledge/review.md` under the header `Knowledge for the Review phase`.
- VAL: 1 structure, paths, lines and path hint; 2 severity agreement, deduplication and the 50 cap; 3 native `cannot_repair`; 4 requirement evidence and retention; 5 unread source parts; 6 locked copy; 7 design references; 8 `DecodeSession` rejects trailing data.
- LIF: 1 native approval, block and account; 2 repair verification and `refresh_verification`; 3 allowances and context reset; 4 native Resume; 5 external single session, no Resume; 6 external parts and generated files; 7 CLI usage and input refusals; 8 CLI initial verification and unverified repair.

The request's commands must all pass:

- `test -x spec/check.sh && sh spec/check.sh`
- `grep -q 'review_replay.qnt' spec/README.md`
- `test "$(cat spec/features/*.feature | grep -c '^  Scenario:')" -eq 23`
- `test -f spec/prose/01-material-and-authority.md && test -f spec/prose/02-verdict-validation.md && test -f spec/prose/03-lifecycle-and-cli.md`
- `grep -A1 'name: spec' .kogen/project.yaml | grep -q "run: 'sh spec/check.sh'"`

The protected replacement keeps every existing line byte for byte and inserts only these two lines directly after the line `run: 'GOFLAGS=-trimpath go test ./...'` of the `go-test` check:

```yaml
    - name: spec
      run: 'sh spec/check.sh'
```

## Decisions
- Build applies only the `spec/` files of the single commit on `lab/living-spec` whose tree is `e7425d57177b2fff6336ec4435abc2b2c0f46647` to the working tree, uncommitted; what this Intent states must be true whether or not the branch is reachable (decision: D1, round 1) (assumption: A shaping fetch into a scratch clone found commit 97c61b75bc3c4269c17d4d8e722a96ebf924fe5f with that tree and parent HEAD, adding 11 files of 187,711 bytes; with them and the replacement applied, sh spec/check.sh, gofmt -l, go vet and this Intent's four scenarios passed there. Reachability from the Build host is untested.) (source: request)
- Register the `spec` check only through the protected replacement in `protected-changes.json`: keep every existing line byte for byte and insert only `- name: spec` and `run: 'sh spec/check.sh'` directly after the `go-test` run line; Build does not edit `.kogen/project.yaml` (decision: D2, round 1) (evidence: .kogen/project.yaml) (source: request)
- The delivered `spec/` folder, with no new Go module dependencies, no changes outside `spec/` and `.kogen/project.yaml`, and no comments, docstrings, or TODOs in Go code beyond the `//go:build spec` line (decision: D3, round 1) (constraint: This Intent's own approved acceptance files are published with the Intent and are not edits for Build to make) (evidence: go.mod) (source: request)
- Do not change review behavior, existing tests, or existing files under `features/steps`; every existing configured check stays unchanged (decision: D4, round 1) (evidence: .kogen/project.yaml) (source: request)
- No separate Quint model runs in the spec check, because `contract/testdata/quint/review_replay.qnt` is already replayed by `TestQuintReplay` in `go-test` and the Gherkin scenarios verify the stated invariants directly; in the three prose files every `@` ID names a scenario (decision: D5, round 1) (evidence: contract/testdata/quint/review_replay.qnt; contract/quint_replay_test.go) (source: request)

## Source comparison
- Addressed: the `spec/` layout, README content, three prose files, 23 scenario IDs, runner and script behavior are in "What must be true" and in the four acceptance scenarios.
- Addressed: the protected replacement and its two inserted lines are in protected-changes.json and pinned by the replacement file's SHA-256.
- Addressed: the request's five commands are listed above unchanged.
- Addressed: deferred controls name the 187,711 bytes and `lab/living-spec` in controls.json, with every scenario unproven on `.kogen/project.yaml`.
- Omitted, conflicting or superseded: none.

## Tests
- The living spec folder, its prose, scenario IDs, comment-free tagged Go files, executable script and unchanged module files: scenario "The living spec is delivered with its prose, scenarios and runner" (scenario)
- The configured `spec` check is registered: scenario "The spec check is registered by inserting two lines" (scenario)
- The spec check vets, builds under `TMPDIR` and passes offline: scenario "The spec check runs offline and passes" (scenario)
- The spec check fails on each named defect: scenario "The spec check refuses each kind of defect" (scenario)
- Review behavior stays unchanged: the existing unit and contract tests run by `go-test` (existing)

## Proof size
No existing step observes this repository's spec check, so the step file runs it in disposable copies with one defect injected at a time. The small Go program lists comments with Go's own parser, which the JavaScript steps cannot do.

## Feasibility
- none
