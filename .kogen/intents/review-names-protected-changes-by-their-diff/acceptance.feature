Feature: Name approved replacements of protected files without their text

  Background:
    Given review-names-protected-changes-by-their-diff: a candidate of the Intent "sort-names" changes the protected file "features/steps/list__steps.js" from "one" to "two"
    And review-names-protected-changes-by-their-diff: the candidate adds ".kogen/intents/sort-names/protected-changes.json" with that replacement in base64

  Scenario: The Intent's own replacement file is named without its text
    When review-names-protected-changes-by-their-diff: the review material is made
    Then review-names-protected-changes-by-their-diff: the source holds the heading of ".kogen/intents/sort-names/protected-changes.json" once, followed on the same line by "it holds approved replacements of protected files; Kogen holds each replaced file to exactly these bytes, so the diff of that file is the change; the checkout holds this file"
    And review-names-protected-changes-by-their-diff: the source holds neither base64 value of the replacement

  Scenario: One changed line of a large replaced file makes a small source
    Given review-names-protected-changes-by-their-diff: the replaced file holds 60000 bytes of short lines and only that one changes
    When review-names-protected-changes-by-their-diff: the review material is made
    Then review-names-protected-changes-by-their-diff: the source holds the diff of "features/steps/list__steps.js" with the lines "-one" and "+two"
    And review-names-protected-changes-by-their-diff: the source is under 2000 bytes

  Scenario: Every other added file keeps its full text
    Given review-names-protected-changes-by-their-diff: the candidate also adds the protected file "features/steps/sort-names__steps.js":
      """
      // the steps of sort-names
      """
    And review-names-protected-changes-by-their-diff: the candidate also adds the protected file ".kogen/intents/other/protected-changes.json":
      """
      [{"path": "features/steps/other__steps.js", "before": "dGhyZWUK", "after": "Zm91cgo="}]
      """
    When review-names-protected-changes-by-their-diff: the review material is made
    Then review-names-protected-changes-by-their-diff: the source holds the full text of "features/steps/sort-names__steps.js"
    And review-names-protected-changes-by-their-diff: the source holds the full text of ".kogen/intents/other/protected-changes.json"
    And review-names-protected-changes-by-their-diff: the source holds neither base64 value of the replacement

  Scenario: Only a replacement file in the protected baseline loses its text
    When review-names-protected-changes-by-their-diff: the review material is made with ".kogen/intents/sort-names/protected-changes.json" missing from the protected baseline
    Then review-names-protected-changes-by-their-diff: the source holds the full text of ".kogen/intents/sort-names/protected-changes.json"
    When review-names-protected-changes-by-their-diff: the review material is made
    Then review-names-protected-changes-by-their-diff: the source holds neither base64 value of the replacement

  Scenario: The changed files still list the replacement file
    When review-names-protected-changes-by-their-diff: the review material is made
    Then review-names-protected-changes-by-their-diff: the changed files list ".kogen/intents/sort-names/protected-changes.json" as added with 107 bytes and SHA-256 "791ee6fcea646eeed5096e12d1a7a8697cfc33a66769ca87801b75d25b439c03"
    And review-names-protected-changes-by-their-diff: the returned texts do not hold ".kogen/intents/sort-names/protected-changes.json"
    And review-names-protected-changes-by-their-diff: the source holds neither base64 value of the replacement
