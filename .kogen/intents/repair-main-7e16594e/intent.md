# Repair the Quint replay check on main

Slug: repair-main-7e16594e
Model: not applicable — the change only resolves where a test finds its tools
Acceptance:
- .kogen/intents/repair-main-7e16594e/acceptance.feature
- features/steps/repair-main-7e16594e__steps.js

Commit `7e16594eb102429129174e9d7a881384fd0ea91b` on `KogenWorks/kogen-review` `main` fails declared checks. Repair the repository so every declared check passes on `main`. The reported failure of `GOFLAGS=-trimpath go test ./...`:

```
les]
?   	github.com/KogenAI/kogen-review/features/steps/review-session-rejects-trailing-json__driver	[no test files]
?   	github.com/KogenAI/kogen-review/features/steps/review-structured-repair-boundary__driver	[no test files]
?   	github.com/KogenAI/kogen-review/features/steps/screen-review-runs-no-simulator__driver	[no test files]
ok  	github.com/KogenAI/kogen-review/review	44.994s
FAIL

exit 1
```

Cause: `TestQuintReplay` in `contract/quint_replay_test.go` fails with `the Quint tool is unavailable: the caller must set KOGEN_NODE and KOGEN_QUINT` when the check runs without those variables. `contract/main_test.go` reads them before it strips every `KOGEN_*` variable, so the lookup of the installed Kogen belongs there. The failure message keeps naming `KOGEN_NODE` and `KOGEN_QUINT` and also says that an installed `kogen` on PATH serves.

Update `README.md` (setup and testing) and `contract/README.md` to say that `go test ./...` needs Kogen's Node and Quint, from those variables or from an installed `kogen` on PATH.

## Decisions
- Every declared check passes on `main`: when `KOGEN_NODE` or `KOGEN_QUINT` is unset, the contract suite takes the missing tool from the installed Kogen whose `kogen` program is on PATH, resolving symlinks to the program and reading its install root (the parent of its `bin` folder) with `verify.ToolsFromInstall`; a value the caller sets wins (decision: D1, round 1) (constraint: the change stays in the contract test suite and the READMEs; no production code, project configuration or new dependency changes) (evidence: contract/main_test.go; contract/quint_replay_test.go; go.mod; .kogen/project.yaml) (assumption: A host with neither the two variables nor an installed kogen on PATH still fails the go-test check, because the Quint tool is not a Go module dependency of this repository) (source: request)
- TestQuintReplay still generates a real Quint trace and fails, never skips, when no Quint tool is available (decision: D2, round 1) (evidence: contract/quint_replay_test.go; spec/README.md) (source: request)

## Source comparison
- addressed: the failing `GOFLAGS=-trimpath go test ./...` check on `main`; the only failing test without the two variables is `TestQuintReplay`.
- addressed: every declared check passes on `main`; the other configured checks need no change.

## Tests
- The Quint replay finds its tools through an installed Kogen when the variables are unset: `TestQuintReplay` in `contract/quint_replay_test.go`, run without them by the acceptance scenario (scenario)
- The replay fails and does not skip when no tool is available: the acceptance scenario's run without `kogen` on PATH (scenario)
- Replay results and Review behaviour are unchanged: the existing contract and review tests (existing)

## Feasibility
- none
