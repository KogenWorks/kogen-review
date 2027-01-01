# Disallow .kogen/intents/<slug>/ in diffs in kogen-

Slug: kogen-review-disallow-intent-dir-in-diffs
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Disallow .kogen/intents/<slug>/ in diffs in kogen-

### Problem
`review/material.go` in `KogenWorks/kogen-review` (lines 466-482) skips `ownPackage := ".kogen/intents/" + slug + "/"` when checking diffs for committed intent files. Because builds should no longer commit `.kogen/intents/<slug>/`, allowing `ownPackage` lets intent packages leak into repository diffs.

### Need
Remove the `ownPackage` exemption in `committedIntentFindings` in `review/material.go` so any added or changed file under `.kogen/intents/` produces a blocking finding.

### Acceptance
1. Adding or changing a file under `.kogen/intents/<slug>/` (for the active slug as well as any other slug) produces a blocking finding in `committedIntentFindings`.
2. Existing checks for unrelated paths are unchanged.
3. `go test ./...` passes.
