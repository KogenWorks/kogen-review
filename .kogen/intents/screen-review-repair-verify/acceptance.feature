Feature: Return screen review repairs before blocking

  This feature ensures that when a screen review repairs the candidate and answers changes, Kogen verifies and returns the repair once before blocking with review_blocked.

  Scenario: Screen review repair is verified once before blocking
    Given screen-review-repair-verify: a screen review fixture with a design reference and executable screen script
    When screen-review-repair-verify: the reviewer edits the candidate and answers changes on each turn
    Then screen-review-repair-verify: the repair is verified once and the second changes blocks with review_blocked
