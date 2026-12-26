# kogen-review Living Specification

`kogen-review` implements Kogen's independent review and repair phase:

- `review` package: builds review authority and candidate source (`MaterialOf`), validates submissions (`Validate`, `submit_review`), runs the native independent reviewer (`Independent.Review` / `Independent.Resume`), and runs the external-executor reviewer (`External.Review` / `External.Resume`, including multi-part splitting and large generated-file verification).
- `cmd/kogen-review`: standalone CLI reviewing a candidate in a Git checkout without a Build, running initial verification first and printing one JSON result line on stdout.

## Layout

- `spec/prose/` — topic specifications mapping every promised behavior:
  - `01-material-and-authority.md`
  - `02-verdict-validation.md`
  - `03-lifecycle-and-cli.md`
- `spec/features/` — 23 executable Gherkin scenarios one for every `@` ID in `spec/prose/`:
  - `01-material-and-authority.feature` (`@MAT-1` .. `@MAT-7`)
  - `02-verdict-validation.feature` (`@VAL-1` .. `@VAL-8`)
  - `03-lifecycle-and-cli.feature` (`@LIF-1` .. `@LIF-8`)
- `spec/gherkin_test.go`, `spec/spec_test.go` and `spec/promise_test.go` — zero-dependency Go runner (`//go:build spec`, offline, parallel) executing all scenarios against `review` and a freshly built `cmd/kogen-review` binary.
- `spec/check.sh` — configured `spec` check entry point run on every Build.

## Running

```sh
sh spec/check.sh
```

`spec/check.sh` vets `./spec`, builds `cmd/kogen-review` and the `spec` test binary against the current tree into a temporary cache directory under `TMPDIR`, and runs all scenarios offline with `-test.count=1`.

## Why `spec/check.sh` runs no separate Quint model

`kogen-review` already maintains a Quint model (`contract/testdata/quint/review_replay.qnt`) that `contract/quint_replay_test.go` (`TestQuintReplay`) replays against `review.Independent.Review` during `go test ./...`, and the outer review-commit protocol is modeled in `KogenWorks/kogen/spec/quint/build.qnt`. Adding a separate Quint check inside `spec/check.sh` would duplicate that coverage, add multi-second Quint startup overhead, and fail when checks run directly without `KOGEN_QUINT`. The stateful review invariants stated in `spec/prose/` (exact-tree approval binding, repair verification, blocker reopening, allowance caps, working-context reset, and multi-part custody) are verified directly against the real package by the Gherkin scenarios.

## Outside this spec

Live provider network calls, OS signal interruption handling (`SIGINT`/`SIGTERM`), and live Studio rules server fetches are outside this offline spec.
