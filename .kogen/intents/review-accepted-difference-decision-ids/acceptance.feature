Feature: Require verified decision IDs for accepted design differences
  This feature exercises review.Validate and review.MaterialOf over scratch candidates with
  kogen-design-reference blocks and .kogen/local/knowledge/review.md fixtures.

  Scenario: Only omission-section accepted or confirmed decision IDs approve a listed difference
    Given review-accepted-difference-decision-ids: a candidate with review knowledge containing omission, non-omission, retired, proposed, fenced, and post-level-1 headings
    When review-accepted-difference-decision-ids: approvals cite valid omission-section decision IDs and invalid or missing-file IDs
    Then review-accepted-difference-decision-ids: approvals citing active omission-section accepted, confirmed, and revision decision IDs are accepted
    And review-accepted-difference-decision-ids: approvals citing non-omission, retired, proposed, fenced, post-level-1, prose-word, unknown, or missing-file IDs are refused with what to record

  Scenario: Legacy or malformed accepted_differences entries refuse while approvals without differences skip reading the knowledge file
    Given review-accepted-difference-decision-ids: a candidate whose review knowledge path is an unreadable directory and whose design reference has malformed or legacy accepted_differences
    When review-accepted-difference-decision-ids: approvals with listed differences run for each malformed or legacy entry and an approval with no visual differences runs
    Then review-accepted-difference-decision-ids: every malformed or legacy entry is refused without crashing and names the file, difference, repair or blocking-finding guidance, missing valid decision ID, what to record, and omissions section
    And review-accepted-difference-decision-ids: an approval with no visual differences is accepted without reading the review knowledge file

  Scenario: Review guidance requires a verified omission-section decision authorizing the difference
    Given review-accepted-difference-decision-ids: an approved Intent that declares a kogen-design-reference block
    When review-accepted-difference-decision-ids: the review material is assembled
    Then review-accepted-difference-decision-ids: the review material requires a verified accepted decision ID from the omissions section of the review knowledge file whose recorded text authorizes that visual difference on that picture
