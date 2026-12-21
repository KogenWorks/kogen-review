Feature: Compare built screens with design references
  This feature exercises Review's visual comparison gate and executor image-delivery check over a saved candidate.

  Scenario: Missing comparison row is refused
    Given review-compares-screen-with-reference: a saved candidate with a kogen-design-reference block naming "a.png" and a kept acceptance capture
    When review-compares-screen-with-reference: the reviewer submits an approval with no comparison row for "a.png"
    Then review-compares-screen-with-reference: Review refuses the approval with feedback naming "a.png"

  Scenario: Capture hash mismatch is refused
    Given review-compares-screen-with-reference: a saved candidate with a kogen-design-reference block naming "a.png" and a kept acceptance capture
    When review-compares-screen-with-reference: the reviewer submits an approval whose capture hash differs from the recorded capture for "a.png"
    Then review-compares-screen-with-reference: Review refuses the approval with feedback naming "a.png"

  Scenario: Difference row is accepted and recorded
    Given review-compares-screen-with-reference: a saved candidate with a kogen-design-reference block naming "a.png" and a kept acceptance capture
    When review-compares-screen-with-reference: the reviewer opens both images and submits a complete comparison row for "a.png" with same no and one difference
    Then review-compares-screen-with-reference: Review approves on the saved tree and records the difference for "a.png"

  Scenario: Executor without image delivery stops
    Given review-compares-screen-with-reference: a saved candidate with a kogen-design-reference block naming "a.png" and a kept acceptance capture
    When review-compares-screen-with-reference: an external executor "text-only-executor" without image delivery reviews the candidate
    Then review-compares-screen-with-reference: Review stops with a message naming "text-only-executor" and no verdict

  Scenario: Intent without design reference is unchanged
    Given review-compares-screen-with-reference: a saved candidate with no kogen-design-reference block
    When review-compares-screen-with-reference: the reviewer submits the same plain approval without comparison rows
    Then review-compares-screen-with-reference: Review approves on the saved tree with no comparison rows recorded
