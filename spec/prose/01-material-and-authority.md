# Material and Authority

## Catalog, diffs, and added texts (`@MAT-1`)

`review.MaterialOf` builds the review material for a candidate pass from the start commit and the candidate tree:

- `Files` lists every changed, added, or deleted path with `path`, `status`, `mode`, `git_object`, `bytes`, and `sha256`.
- Existing and deleted paths appear in the diff against start HEAD; added UTF-8 files are summarized by mode, byte count, and line count with a checkout pointer by default (and include full text only when `Input.FullContext` is true); binary added files are marked `(binary)` without raw bytes.
- A deleted file in the folder of an earlier Intent (`.kogen/intents/<slug>/` of any slug but the reviewed Intent's) is listed by its path and deleted status only, with no diff and so no content or hunks.
- An edited file named in `Candidate.AllowedProtected` is catalogued and diffed in full like any other file.
- When `Candidate.AllowedProtected` is not empty, `Authority` lists each entry as `- <path>: <reason>` under `Allowed protected edits`, below the protected paths.
- For an ordinary (non-request) Intent, `Authority` includes the Intent text, `acceptance.feature`, `README.md` read from start HEAD (or from the checkout when `README.md` is in `Candidate.Protected`), testing rules, protected paths, and configured commands.

- For ordinary and request Intents alike, `Authority` includes the living spec of the candidate tree: every regular file directly in `spec/quint/` ending in `.qnt` and directly in `spec/features/` ending in `.feature`, each whole, under a heading naming its repository path, in path order, after `acceptance.feature`. A symlink or gitlink there is not followed, a repository without such files gets no such section, and a file that cannot be read from the tree returns an error from `MaterialOf`.
- No model file of `.kogen/intents/<slug>/` or `.kogen/models/<slug>/` is read into `Authority`.

## Request Intents receive lean authority (`@MAT-2`)

`review.IsRequestIntent` matches an Intent whose text contains the exact line `Model: not applicable — the request is the whole contract` before its first `## ` heading and contains a `## Request` section. For a request Intent:

- `Authority` omits `# Project instructions (README.md)` and `# Testing rules (docs/testing-rules.md)`.
- When `acceptance.feature` is absent, `Authority` omits the `# acceptance.feature` section rather than emitting a pure-removal notice.
- Fenced `kogen-locked-copy` and `kogen-design-reference` blocks inside a request Intent are not activated.

## Pure-removal acceptance and unreadable feature handling (`@MAT-3`)

For a non-request Intent, an absent `acceptance.feature` produces the pure-removal notice in `# acceptance.feature`, whereas an unreadable `acceptance.feature` (for example a directory at that path) returns an error from `MaterialOf`.

## Long-line diff shortening (`@MAT-4`)

When a diff hunk contains a line exceeding 4,096 bytes, `MaterialOf` replaces that hunk with word-diff pieces prefixed by the shortening notice, trimming long unchanged runs while preserving every removed and added piece. Hunks whose lines stay within 4,096 bytes remain ordinary line diffs without the shortening notice.

## Shared test support detection (`@MAT-5`)

`MaterialOf` prefixes the diff with `shared test support changed: <paths>` when a modified non-renamed path is a shared test helper (such as `test_helper.rb` or a file under `test/support/`) or a manifest (`go.mod`, `package.json`) with a change beyond a plain version bump. A plain version bump in `go.mod` or `package.json`, or a pure rename of a shared test helper, does not emit that line.

## Screen review guidance (`@MAT-6`)

`MaterialOf` appends the `# Screen review` guidance only when a non-request Intent declares a `kogen-design-reference` block and the checkout contains an executable regular file at `scripts/screen`. When `scripts/screen` is absent, is not a regular file, or lacks execute bits, the block is omitted.

## Review knowledge delivery (`@MAT-7`)

When `.kogen/local/knowledge/review.md` exists in the checkout, `Independent.Review` adds a user message beginning with `Knowledge for the Review phase` containing its text directly after the first prepared message (the authority), before the per-round diagnostic and source messages, so that the opening shared by review rounds stays byte-stable. The external reviewer's stable brief likewise carries the authority, that knowledge and the task before the caller's diagnostic and staged plan context. When the file is absent, no such message is added.
