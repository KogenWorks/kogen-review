Feature: Block committed intent paths in Review

  This feature ensures kogen-review mechanically blocks any candidate diff that adds or modifies files under `.kogen/intents/` while allowing clean candidates that leave historical `.kogen/intents/` files untouched.

  Scenario: Native review blocks an added intent path
    Given review-block-committed-intents: a candidate scenario "native-added"
    When review-block-committed-intents: review runs on the candidate
    Then review-block-committed-intents: it stops with "candidate/review_blocked"
    And review-block-committed-intents: the blocking finding names ".kogen/intents/sample/notes.md"
    And review-block-committed-intents: no model request is sent

  Scenario: Native review blocks a modified intent path
    Given review-block-committed-intents: a candidate scenario "native-modified"
    When review-block-committed-intents: review runs on the candidate
    Then review-block-committed-intents: it stops with "candidate/review_blocked"
    And review-block-committed-intents: the blocking finding names ".kogen/intents/sample/notes.md"
    And review-block-committed-intents: no model request is sent

  Scenario: Native review approves a clean candidate without intent path changes
    Given review-block-committed-intents: a candidate scenario "native-clean"
    When review-block-committed-intents: review runs on the candidate
    Then review-block-committed-intents: it returns verdict "approve" with no blocking findings

  Scenario: External review blocks an added intent path before starting a session
    Given review-block-committed-intents: a candidate scenario "external-added"
    When review-block-committed-intents: review runs on the candidate
    Then review-block-committed-intents: it stops with "candidate/review_blocked"
    And review-block-committed-intents: the blocking finding names ".kogen/intents/sample/notes.md"
    And review-block-committed-intents: no executor session is started
