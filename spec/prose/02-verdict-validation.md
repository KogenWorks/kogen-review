# Verdict Validation

## Structural, path, and line checks (`@VAL-1`)

`review.Validate` rejects `submit_review` submissions whose `verdict` is not `approve` or `changes`, whose `findings` is not a JSON array of objects, or where any finding has a missing or non-string `path` or `message`, a blank `path` or `message`, a `severity` other than `blocking` or `note`, a non-integer `line` (such as `1.5`), a `line < 1`, a `line` past EOF of an existing file, or a path that is absolute, climbs above the checkout (`../`), or resolves through a symlink outside the checkout root. When a nonexistent relative path uniquely matches the suffix of a changed path in the review catalog, the refusal appends `; did you mean <path>`.

## Verdict-severity agreement, deduplication, and capping (`@VAL-2`)

- `approve` with any `blocking` finding is refused, naming the blocking location.
- `changes` with zero `blocking` findings is refused, naming note locations when notes exist and directing the reviewer to raise one to `blocking` or submit `approve`.
- Identical findings (same path, line, severity, and trimmed message) are collapsed to one, and each severity keeps at most 50 findings in submitted order while recording overflow counts in `Verdict.Dropped`.

## Native `cannot_repair` boundary (`@VAL-3`)

In native Review:

- A `changes` verdict without a non-blank `cannot_repair` string is refused.
- A `changes` verdict whose `cannot_repair` text does not appear (case-insensitively) inside at least one `blocking` finding's message is refused.
- An `approve` verdict that supplies `cannot_repair` is refused.

## Requirement evidence and retention (`@VAL-4`)

- On `approve`, every `requirements` entry must have `met: true` and eligible evidence other than `none`.
- A native `probe` citation (matched by exact command or recorded `probe-N` ref) must have run in this review, exited `0`, run on the current candidate tree, and named a file or directory of the current tree.
- An `acceptance` citation must name a passed scenario (or unique step) of the current tree's pass, or a scenario template title as written, which cites every scenario made from it and requires all of them to have passed; unknown, failed, stale, or ambiguous step citations are refused.
- A `check` citation must name a passed configured check of the current tree's pass; unknown, failed, or stale check citations are refused.
- Duplicate requirement identities (trimmed, collapsed whitespace, case-insensitive) merge with `met: false` winning; a later `approve` cannot drop a requirement listed by an earlier accepted submission of the same review.
- On `changes`, every `met: false` requirement must be quoted in a `blocking` finding's message.

## Unread pinned source parts (`@VAL-5`)

When `Env.Unread` reports unread pinned source parts in native Review, both `approve` and `changes` are refused before accepting a verdict.

## Locked copy obligations (`@VAL-6`)

When a non-request Intent declares a top-level `kogen-locked-copy` block, an `approve` verdict must include a `requirements` row matching each declared `requirement` identity whose `rendered` object matches `surface`, `copy`, `role`, and `name` as exact strings. A missing row is refused naming the requirement and the surface to observe, without echoing the declared copy, role or name; missing or non-string fields and differing values are refused naming the offending fields without echoing any declared value.

## Design references and accepted differences (`@VAL-7`)

When a non-request Intent declares a top-level `kogen-design-reference` block, an `approve` verdict on the pass tree must supply a matching `design_references` row whose `reference_sha256`, `capture_sha256`, and `capture_tree` match the declaration and kept acceptance capture, and native Review requires prior successful `view_image` calls on both the reference file and the kept capture. Any listed difference not authorized by an `accepted_differences` entry backed by an accepted decision ID in the omissions section of `.kogen/local/knowledge/review.md` is refused; an authorized difference is accepted and returned in `Verdict.AcceptedDifferences`.

## Strict session decoding (`@VAL-8`)

`review.DecodeSession` rejects any trailing JSON data after the first session object.
