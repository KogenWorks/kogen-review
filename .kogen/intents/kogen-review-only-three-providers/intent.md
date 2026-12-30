# Drop removed providers from kogen-review

Slug: kogen-review-only-three-providers
Model: not applicable — stateless flag removal and provider cleanup
Acceptance:
- .kogen/intents/kogen-review-only-three-providers/acceptance.feature
- features/steps/kogen-review-only-three-providers__steps.js

Remove the `-base-url` option from `kogen-review` so passing it fails as an ordinary unknown-option error, stop forwarding `project.Role.BaseURL` in `cmd/kogen-review/main.go` and `review/role.go`, and remove every offer, mention, and test of the removed providers (`supergrok`, `openai-compatible`, `messages-compatible`) outside earlier Intent records under `.kogen/intents/`. Tests and earlier step harnesses that used a removed provider as a stand-in use a supported provider through the existing loopback test settings (`KOGEN_PROVIDER_URL`). ChatGPT, Claude and Gemini continue to behave as before against the current pinned components; no dependency pin changes.

This change edits protected file features/steps/k-consumes-review__fixtures.js: Remove the project.Role.BaseURL reference after cmd/kogen-review and review/role.go stop using it.
This change edits protected file features/steps/k-review-acceptance-citation-names-one-scenario__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-binding-requirements-accepted-only__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-cost-and-effect-record__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-denied-check-is-environment__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-ignored-call-after-rejected-verdict__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-parts-earlier-repairs-named__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-prose-allowance-per-streak__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-prose-allowance-per-streak__steps.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-requirement-identity-normalized__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-round-cap-outcome__steps.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-saved-candidate-check-evidence__steps.js: Replace -provider openai-compatible and -base-url with the supported loopback provider setting KOGEN_PROVIDER_URL.
This change edits protected file features/steps/k-review-unrun-evidence-not-met__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/k-review-unrun-evidence-not-met__steps.js: Replace -provider openai-compatible and -base-url with the supported loopback provider setting KOGEN_PROVIDER_URL.
This change edits protected file features/steps/k-review-wide-change-cost-linear__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/kogen_review_cmd.js: Replace the removed OpenAI-compatible fake description and $BASE_URL handling with the supported loopback provider setting KOGEN_PROVIDER_URL.
This change edits protected file features/steps/kogen_review_cmd_controls/good_main.go.txt: Remove -base-url, the openai-compatible description, and BaseURL forwarding from the control copy.
This change edits protected file features/steps/manifest-change-needed-at-runtime__driver/main.go: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/public_tree_controls/good_README.md.txt: Remove -base-url from the README control copy.
This change edits protected file features/steps/require-trusted-approval-for-regeneration__driver/probe_test.go.txt: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/requirement_ledger_steps.js: Replace the removed OpenAI-compatible wording in the assertion message.
This change edits protected file features/steps/review-account-is-recorded__driver/main.go: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-catch-stale-redundant-intent-changes__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-cli-role-flag-forwarding__steps.js: Remove the ignores the supplied base URL mutant, replace the supergrok default mutant with anthropic, and match Effort: *effort without a trailing comma so mutants still compile against cmd/kogen-review/main.go.
This change edits protected file features/steps/review-focus-check-before-evidence-only-stop__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-judges-permitted-silencing__driver/main.go: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-refresh-verify-after-repair__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-reopen-exhausted-evidence-check__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.
This change edits protected file features/steps/review-shared-test-support-edit-flagged__driver.js: Replace the removed openai-compatible stand-in provider with chatgpt.

## Decisions
- Remove the `-base-url` flag, usage entry, doc comment, and `BaseURL: *baseURL` forwarding from `cmd/kogen-review/main.go` so passing `-base-url` returns Go's standard unknown-option error with exit 2 (evidence: cmd/kogen-review/main.go) (source: request)
- Stop forwarding `BaseURL` in `review.ProviderRole` so no role base address is forwarded to the provider layer (evidence: review/role.go) (source: request)
- Update `README.md` to drop `[-base-url URL]` and `-base-url` from the command synopsis and prose (evidence: README.md) (source: request)
- Update `cmd/kogen-review/main_test.go`, `cmd/kogen-review/rerun_test.go`, `review/role_test.go`, `review/account_test.go`, `review/parts_catalog_test.go`, `consumes/kogen-coordinator/api_test.go`, `consumes/kogen-coordinator/project_test.go`, `consumes/kogen-coordinator/README.md`, `consumes/kogen-loop/provider_test.go`, and `consumes/kogen-loop/README.md` to drop removed providers and `BaseURL` forwarding and use `chatgpt` with `KOGEN_PROVIDER_URL` where a loopback fake is needed (evidence: cmd/kogen-review/main_test.go; cmd/kogen-review/rerun_test.go; review/role_test.go; review/account_test.go; review/parts_catalog_test.go; consumes/kogen-coordinator/api_test.go; consumes/kogen-coordinator/project_test.go; consumes/kogen-coordinator/README.md; consumes/kogen-loop/provider_test.go; consumes/kogen-loop/README.md) (source: request)
- Keep `.kogen/intents/` records untouched and update all 29 earlier Intent step/helper files under `features/steps/` that reference removed providers, `-base-url`, or `BaseURL`, including `features/steps/review-cli-role-flag-forwarding__steps.js` (replacing `supergrok` with `anthropic`, dropping the base URL mutant, and matching `Effort: *effort` without a trailing comma) (evidence: features/steps/review-cli-role-flag-forwarding__steps.js; features/steps/kogen_review_cmd.js; features/steps/k-consumes-review__fixtures.js) (source: request)
- Keep `go.mod` pinned component versions unchanged and keep `opencode-go` untouched because the request moves no pin and names only `supergrok`, `openai-compatible`, and `messages-compatible` as removed providers (evidence: go.mod; consumes/kogen-loop/provider_test.go) (source: request)
- ChatGPT, Claude and Gemini behave as before and no removed provider is offered, named or tested outside earlier Intent records (source: request)

## Source comparison
- `cmd/kogen-review/main.go`: removes `-base-url`, its usage line entry, and `BaseURL: *baseURL` forwarding; preserves `-root`, `-start`, `-slug`, `-provider` (default `chatgpt`), `-model`, `-effort` (default `medium`).
- `review/role.go`: `ProviderRole` copies `Provider`, `Model`, and `Effort` only, dropping `BaseURL`.
- `features/steps/review-cli-role-flag-forwarding__steps.js`: removes the `BaseURL: *baseURL}` mutant, replaces `"supergrok"` with `"anthropic"` in `defaults to another provider`, and updates `Effort: *effort,` to `Effort: *effort` to match `cmd/kogen-review/main.go`.
- All other 28 files under `features/steps/` plus Go tests and READMEs: drop removed provider names (`supergrok`, `openai-compatible`, `messages-compatible`) and `-base-url` / `BaseURL` references, using `chatgpt` and `KOGEN_PROVIDER_URL` for loopback fakes.
- `.kogen/intents/<other-slug>/`: earlier Intent records are exempted and left unchanged.
- `go.mod` and `opencode-go`: unchanged.

## Tests
- Passing `-base-url` to `kogen-review` fails as an unknown option with exit 2 and no `-base-url` in usage: scenario `kogen-review rejects -base-url as an unknown option` (scenario)
- `review.ProviderRole` forwards no role base address while keeping provider, model and effort: scenario `ProviderRole does not forward a role base address` and `review/role_test.go` (scenario)
- No removed provider or `-base-url` option remains outside earlier Intent records, and `cmd/`, `review/`, and `features/steps/review-cli-role-flag-forwarding__steps.js` carry no `BaseURL` reference: scenario `No removed provider or base-url option remains outside earlier Intent records` (scenario)
- Existing tests and checks stay green without moving pins: configured checks `format`, `compile`, `vet`, `go-test`, and `spec` (existing)

## Feasibility
- none
