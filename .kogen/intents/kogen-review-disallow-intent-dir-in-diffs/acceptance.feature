# model: none — stateless path-prefix check on diff file entries with no ordering or concurrency
# Acceptance line 3 ("go test ./... passes.") is verified by the configured go-test check rather than an acceptance scenario.
Feature: Disallow active intent directory in diffs

  Scenario: Native review blocks an added file under the active slug intent directory
    Given kogen-review-disallow-intent-dir-in-diffs: a candidate scenario "native-own-added"
    When kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate
    Then kogen-review-disallow-intent-dir-in-diffs: it stops with "candidate/review_blocked"
    And kogen-review-disallow-intent-dir-in-diffs: the blocking finding names ".kogen/intents/fixture/notes.md"
    And kogen-review-disallow-intent-dir-in-diffs: no model request is sent

  Scenario: Native review blocks a modified file under the active slug intent directory
    Given kogen-review-disallow-intent-dir-in-diffs: a candidate scenario "native-own-modified"
    When kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate
    Then kogen-review-disallow-intent-dir-in-diffs: it stops with "candidate/review_blocked"
    And kogen-review-disallow-intent-dir-in-diffs: the blocking finding names ".kogen/intents/fixture/notes.md"
    And kogen-review-disallow-intent-dir-in-diffs: no model request is sent

  Scenario: External review blocks an added file under the active slug intent directory
    Given kogen-review-disallow-intent-dir-in-diffs: a candidate scenario "external-own-added"
    When kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate
    Then kogen-review-disallow-intent-dir-in-diffs: it stops with "candidate/review_blocked"
    And kogen-review-disallow-intent-dir-in-diffs: the blocking finding names ".kogen/intents/fixture/notes.md"
    And kogen-review-disallow-intent-dir-in-diffs: no executor session is started

  Scenario: Native review blocks an added file under another slug intent directory
    Given kogen-review-disallow-intent-dir-in-diffs: a candidate scenario "native-other-added"
    When kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate
    Then kogen-review-disallow-intent-dir-in-diffs: it stops with "candidate/review_blocked"
    And kogen-review-disallow-intent-dir-in-diffs: the blocking finding names ".kogen/intents/other/notes.md"
    And kogen-review-disallow-intent-dir-in-diffs: no model request is sent

  Scenario: Native review approves a candidate that only changes unrelated paths
    Given kogen-review-disallow-intent-dir-in-diffs: a candidate scenario "native-unrelated"
    When kogen-review-disallow-intent-dir-in-diffs: review runs on the candidate
    Then kogen-review-disallow-intent-dir-in-diffs: it returns verdict "approve" with no blocking findings
