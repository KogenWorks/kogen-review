# Avoid unnecessary delivery re-review

Slug: avoid-unnecessary-delivery-rereview
Model: not applicable — the request is the whole contract
Acceptance:

## Feasibility

- none

## Source comparison

- addressed: the request below is the whole contract, quoted unchanged.

## Request

### Avoid unnecessary delivery re-review

### Problem
When `kogen-review/review/independent.go:714` detects that a file changed after candidate contents were delivered to the reviewer, it rejects the verdict and returns the diff (`review/independent.go:599`), forcing a full verification re-run and second review pass even for reviewer-owned edits like `build/protected_edits_test.go`.

### Need
Reviewer-owned edits and repairs made through the reviewer's Kogen tool flow must not be flagged as unattributed external modifications or trigger a redundant reject, verify, and re-review cycle.

### Acceptance
1. Investigate why `kogen-review/review/independent.go:714` flags reviewer-owned edits on paths like `build/protected_edits_test.go` after delivery.
2. Update attribution or snapshot tracking so changes authorized through the reviewer's tool flow do not trigger a redundant reject, verify, and re-review cycle.
3. Existing `kogen-review/review/delivery_progress_test.go` and `kogen-review/contract/independent_test.go` continue to reject unattributed external edits.
