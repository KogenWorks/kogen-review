# Read the living spec in review materials

Slug: review-living-spec-quint
Model: not applicable — the change only alters which files the review material is built from
Acceptance:
- .kogen/intents/review-living-spec-quint/acceptance.feature
- features/steps/review-living-spec-quint__steps.js
- features/steps/review-living-spec-quint__driver/main.go

`kogen-review` reads the living `spec/quint/*.qnt` and `spec/features/*.feature` files in review materials. Today `review/material.go` reads `project.ModelPath(in.Intent.Slug)` (`.kogen/intents/<slug>/model.qnt`) and nothing under `spec/quint/`. That model section is removed and replaced by the living files. The Intent's own `acceptance.feature` section stays as it is.

## Decisions
- `kogen-review` reads the living `spec/quint/*.qnt` and `spec/features/*.feature` files in review materials. (source: request)
- No dependency on committed `.kogen/intents/<slug>/model.qnt` or `.kogen/models/<slug>/model.qnt`: the `model.qnt` section of the material and its unreadable-model notice are removed, with no fallback to either path. (evidence: review/material.go) (source: request)
- The living files are read from the verified candidate tree (`in.Evidence.Pass.Tree`) through the candidate's Git repository, so the reviewer sees the spec as the candidate leaves it and a read failure stops the review. (evidence: review/material.go) (assumption: the candidate's spec, not the start commit's, is the living spec the reviewer should read) (source: request)
- Only regular files directly in `spec/quint/` ending in `.qnt` and directly in `spec/features/` ending in `.feature` are read; a symlink or gitlink there is not followed, and a repository without such files gets no such section. (source: request)
- Each living file goes whole into `Authority`, under a heading naming its repository path, in path order, where the model section was, for ordinary and request Intents alike. (evidence: review/material.go; review/external.go) (assumption: the added size is acceptable; a large living spec leaves less room for source under the external review prompt ceiling, and the existing context budget stop applies unchanged) (source: request)

## Source comparison
- `kogen-review` and `review/material.go` reading `project.ModelPath(in.Intent.Slug)`: addressed, the call is removed.
- `.kogen/intents/<slug>/model.qnt` and `.kogen/models/<slug>/model.qnt`: addressed, neither is read; the second is not read today.
- `spec/quint/` with zero references: addressed, `spec/quint/*.qnt` is read together with `spec/features/*.feature`.

## Tests
- The material carries every living `.qnt` and `.feature` file of the candidate tree for ordinary and request Intents, and no other file of those folders as living spec, including a symlink: add a Go test beside the material tests in `review/` (integration)
- The material no longer has a model section, and the consumer suite no longer pins `project.ModelPath`: update `consumes/kogen-coordinator/api_test.go`, `consumes/kogen-coordinator/project_test.go` and the table and text in `consumes/kogen-coordinator/README.md` (integration)
- The living spec of this repository states the new material rule: update `spec/prose/01-material-and-authority.md`, and the `@MAT-1` scenario in `spec/features/01-material-and-authority.feature` with its steps in `spec/spec_test.go` (scenario)

Also update the description of the review material in `README.md` to name the living spec files.

## Proof size
No existing step or fixture shows the review material of a chosen repository without a model run, so a small driver calls the public `review.MaterialOf` and prints the material for the steps to read.

## One-time proofs
- review code no longer reads an Intent model: `! grep -rnE --exclude='*_test.go' 'ModelPath|model\.qnt' review cmd`
- consumer suite no longer pins the model path: `! grep -rnF 'ModelPath' consumes`

## Feasibility
- none
