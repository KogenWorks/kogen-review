# model: none — single seen-tree snapshot persistence check on reviewer tool edits
Feature: Avoid unnecessary delivery re-review

  # Acceptance line 1: Investigate why kogen-review/review/independent.go:714 flags reviewer-owned edits on paths like build/protected_edits_test.go after delivery.
  Scenario: Reviewer-owned write_file edit is saved in the checkpoint before interruption
    Given avoid-unnecessary-delivery-rereview: a review fixture containing build/protected_edits_test.go
    When avoid-unnecessary-delivery-rereview: the reviewer edits build/protected_edits_test.go with write_file and is interrupted at the tool boundary
    Then avoid-unnecessary-delivery-rereview: the saved checkpoint records the edited tree as seen_tree

  # Acceptance line 2: Update attribution or snapshot tracking so changes authorized through the reviewer's tool flow do not trigger a redundant reject, verify, and re-review cycle.
  Scenario: Resuming after a reviewer-owned edit approves without a delivery rejection
    Given avoid-unnecessary-delivery-rereview: a review fixture containing build/protected_edits_test.go
    When avoid-unnecessary-delivery-rereview: the reviewer edits build/protected_edits_test.go with write_file, resumes after interruption, and approves
    Then avoid-unnecessary-delivery-rereview: the resumed review approves with zero repairs and no changed-after-delivery rejection

  # Acceptance line 3: Existing kogen-review/review/delivery_progress_test.go and kogen-review/contract/independent_test.go continue to reject unattributed external edits.
  Scenario: Unattributed external edit after delivery is still rejected with its diff
    Given avoid-unnecessary-delivery-rereview: a review fixture containing build/protected_edits_test.go
    When avoid-unnecessary-delivery-rereview: an external edit modifies build/protected_edits_test.go after delivery before approval
    Then avoid-unnecessary-delivery-rereview: the first approval is returned with the changed-after-delivery diff and one repair round
