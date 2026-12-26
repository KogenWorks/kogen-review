Feature: Review request Intents with lean authority
  This feature verifies request Intent detection, lean review authority without
  README, testing rules, or a spurious pure-removal notice, ignoring quoted
  design-reference and locked-copy fences in request Intents, and setting
  executor.Brief.Lean only for request Intents with kogen-executor pinned to
  the landed prerequisite commit.

  Scenario: Request Intent detection
    Given review-a-request-without-readme-or-testing-rules: the review driver is ready
    When review-a-request-without-readme-or-testing-rules: the review driver runs case "is-request-intent"
    Then review-a-request-without-readme-or-testing-rules: IsRequestIntent returns true only when the Model line precedes the first second-level heading and a Request section is present

  Scenario: Request Intent authority omits README, testing rules, and absent acceptance feature
    Given review-a-request-without-readme-or-testing-rules: the review driver is ready
    When review-a-request-without-readme-or-testing-rules: the review driver runs case "authority"
    Then review-a-request-without-readme-or-testing-rules: the request Intent authority omits project instructions, testing rules, and an absent acceptance section

  Scenario: Non-request Intent keeps README, testing rules, and pure-removal notice
    Given review-a-request-without-readme-or-testing-rules: the review driver is ready
    When review-a-request-without-readme-or-testing-rules: the review driver runs case "authority"
    Then review-a-request-without-readme-or-testing-rules: the non-request Intent authority retains project instructions, testing rules, and the pure-removal notice

  Scenario: Request Intent ignores quoted design-reference and locked-copy fences
    Given review-a-request-without-readme-or-testing-rules: the review driver is ready
    When review-a-request-without-readme-or-testing-rules: the review driver runs case "quoted-fences"
    Then review-a-request-without-readme-or-testing-rules: the request Intent ignores both fences while the non-request Intent enforces them

  Scenario: External review sets Brief.Lean only for request Intents and pins landed kogen-executor
    Given review-a-request-without-readme-or-testing-rules: the review driver is ready
    When review-a-request-without-readme-or-testing-rules: the review driver runs case "external-brief"
    Then review-a-request-without-readme-or-testing-rules: go.mod and go.sum pin kogen-executor commit c8650ee652c8 and Brief.Lean is true only for the request Intent
