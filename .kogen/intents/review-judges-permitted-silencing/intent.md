# Tell reviewers to judge permitted silences

Slug: review-judges-permitted-silencing
Model: not applicable — the change adds one fixed rule to the reviewer's texts; it adds no state, transition or interacting rule
Acceptance:
- .kogen/intents/review-judges-permitted-silencing/acceptance.feature
- features/steps/review-judges-permitted-silencing__steps.js
- features/steps/review-judges-permitted-silencing__driver/main.go

Build will refuse a silencing comment that the approved Intent does not permit, also when the independent reviewer adds it in a repair. The reviewer's texts do not say so, and nobody is asked whether the reason of a permitted silence is true. This change adds one rule of two sentences:

1. `Repair what a check reports; never add a comment or annotation that silences a check, and never change a lint configuration, unless the approved Intent permits that exact rule and file.`
2. `When the Intent permits one, check that the reason it gives is true for the code or configuration it covers; when it is false, remove the silence and repair the code, or report a blocking finding.`

The rule is held once in the code, as the rule on raised limits (`LimitRaises`) is today, and is carried once by the native reviewer's instructions (`ReviewerInstructions()`, and so `Prompt(true)`, the on_demand reading mode) and once by the task of an external reviewer (`reviewTaskTail`, and so the task of a review in one session and of every part of a review in parts). In each text it stands directly before the rule on raised limits. Nothing else in these texts changes, and nothing is removed.

Refusing a silence is Build's work: this repository gets no second gate, no detector, no setting and no change to verdict validation.

## Decisions
- The rule is one new constant beside `LimitRaises` in `review/policy.go`, used by `ReviewerInstructions()` and by `reviewTaskTail`, directly before `LimitRaises` in both; its two sentences are written nowhere else in the production code (evidence: review/policy.go; review/parts.go) (source: request)
- The rule does not go into `review/prompts/reviewer.md`, because an external reviewer never receives that file (evidence: review/external.go; review/prompts/reviewer.md) (source: request)
- The two sentences form one line, separated by one space, with no label added, as the other shared rules are one line each (evidence: review/policy.go) (assumption: the request fixes the sentences and their place but not the character between them) (source: request)
- With the rule taken out, each of these texts is byte for byte the text of the starting commit; the acceptance pins this by the SHA-256 of each of the four texts at that commit (evidence: review/policy.go; review/parts.go; review/prompt.go) (assumption: the four values were measured during shaping with a throwaway Go test on an unchanged copy of the starting commit) (source: request)
- `review/testdata/prompts_golden.json` is regenerated with `go test ./review -update`, and the hash pinned in `TestReviewerBatchPromptBytesAndToolSchema` is updated to the new text; both change by this rule only, and `review/testdata/defs_golden.json` stays as it is (evidence: review/policy_test.go; review/testdata/prompts_golden.json; README.md) (source: request)
- No file of an earlier Intent changes: the scenarios that read these texts look for other rules' words, which stay (evidence: .kogen/intents/review-catch-stale-redundant-intent-changes/acceptance.feature; .kogen/intents/manifest-change-needed-at-runtime/acceptance.feature) (source: request)
- The hashes of whole external prompts pinned by the Intents `k-review-parts-earlier-repairs-named` and `k-review-wide-change-cost-linear` date from before later rules entered the external task, so this change is not what makes them false (evidence: .kogen/intents/k-review-parts-earlier-repairs-named/acceptance.feature; .kogen/intents/k-review-wide-change-cost-linear/acceptance.feature; review/parts.go) (assumption: read from the history of these files; those two features were not run) (source: request)

## Source comparison
- Addressed: acceptance item 1, both sentences once each in the native instructions and in the external task: scenarios 1 and 3.
- Addressed: acceptance item 2, the same in the on_demand reading mode and for an external review in parts: scenarios 2 and 4.
- Addressed: acceptance item 3, each text without the rule is the text of the starting commit: the last step of every scenario.
- Addressed: the rule stands directly before the rule on raised limits in both texts: the third step of every scenario.
- Addressed: the recorded length and hash in `review/testdata/prompts_golden.json` and the hash pinned in `TestReviewerBatchPromptBytesAndToolSchema`.
- Omitted as requested: refusing a silence, which is Build's work.

## Tests
- Every review text carries the rule once, directly before the rule on raised limits: add a test in `review/policy_test.go` over `ReviewerInstructions()`, `Prompt(true)`, `reviewTask` and `reviewPartsTask` (unit)
- A native and an external reviewer, also on_demand and in parts, are given both sentences once each, and nothing else in the text changes: the four scenarios of `acceptance.feature` (scenario)
- The recorded bytes of the native instructions include the rule: update the hash in `TestReviewerBatchPromptBytesAndToolSchema` and regenerate `review/testdata/prompts_golden.json` (unit)

## Proof size
The steps run in Node.js, while what a reviewer is told can only be observed through Go APIs (`review.Independent`, `review.NewExternal`, `review.Prompt`), and another Intent's driver may not be reused. One small Go driver with a scripted model and a scripted executor therefore runs the real reviews and prints the texts they were given.

## Feasibility
- none
