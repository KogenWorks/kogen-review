Feature: Review material and authority

  @MAT-1
  Scenario: Ordinary review material catalogs changes, diffs existing paths, and shows allowed protected edits in full
    Given a review repository with start files "app.txt", "old.txt" and "guard.sh" and README "Start README\n"
    When the candidate edits "app.txt", deletes "old.txt", adds UTF-8 "added.txt", adds binary "blob.bin", and edits allowed protected "guard.sh"
    And review material is built for the ordinary Intent
    Then the material catalog records changed "app.txt", deleted "old.txt", added "added.txt", added "blob.bin", and changed the allowed protected file
    And the material source contains the diff of "app.txt" and "old.txt", a diff-first summary for "added.txt", a binary marker for "blob.bin", and the full diff of the allowed protected file
    And the material authority lists the allowed protected edit with its reason
    And the material authority contains start README and testing rules, and switches to checkout README when README is protected
    And the material authority carries each living model and feature whole under its path and no committed Intent model
    And the catalog holds exactly the changed paths with their Git mode, object, size and SHA-256, and diffs and added texts are whole

  @MAT-2
  Scenario: Request Intents receive lean authority and ignore locked-copy and design-reference blocks
    Given a review repository with a request Intent containing locked-copy and design-reference fences and no acceptance feature
    When review material is built for the request Intent
    Then IsRequestIntent recognizes the request Intent and rejects a non-request Intent
    And the lean authority omits README, testing rules, acceptance section, locked-copy guidance, and design-reference guidance
    And only the exact request model line before the first section and an exact Request section make a request Intent

  @MAT-3
  Scenario: Non-request pure-removal acceptance notice and unreadable acceptance error
    Given a review repository with a non-request Intent whose acceptance feature is absent
    When review material is built for the ordinary Intent
    Then the material authority contains the pure-removal acceptance notice
    When the acceptance feature path is replaced by a directory
    Then building review material fails with an error

  @MAT-4
  Scenario: Long diff lines are shortened by pieces while short lines stay line diffs
    Given a review repository with a single-line file exceeding 4096 bytes and a short file
    When the candidate changes one token inside the long line and edits the short file
    And review material is built for the ordinary Intent
    Then the long-file diff is shortened with the shortening notice and keeps both removed and added tokens
    And a short-only candidate diff has no shortening notice
    And shortening starts past 4096 bytes and keeps every changed piece and every short hunk

  @MAT-5
  Scenario: Shared test support edits are flagged while plain manifest version bumps and renames are not
    Given a review repository with "test/support/helper.go", "go.mod", and "package.json"
    When the candidate edits "test/support/helper.go" and adds a non-version script to "package.json"
    And review material is built for the ordinary Intent
    Then the material source reports shared test support changed for "package.json" and "test/support/helper.go"
    When the candidate instead makes only plain version bumps in "go.mod" and "package.json"
    And review material is built for the ordinary Intent
    Then the material source omits the shared test support warning
    And manifest changes beyond versions are flagged while added and deleted support files are not

  @MAT-6
  Scenario: Screen review guidance appears only with design reference and executable scripts/screen
    Given a review repository with a design-reference Intent
    When review material is built with no "scripts/screen" and with a non-executable "scripts/screen"
    Then neither material authority contains the screen review guidance
    When "scripts/screen" is made executable and review material is built
    Then the material authority contains the screen review guidance
    And an owner-only execute bit is enough for the screen guidance
    And a symlink at "scripts/screen" to an executable file adds no screen review guidance

  @MAT-7
  Scenario: Review knowledge file is delivered during native review
    Given a review repository with ".kogen/local/knowledge/review.md" containing "Keep API stable."
    When native review runs to approval with and without the knowledge file
    Then the review with knowledge delivers the knowledge header and text, while the review without it does not
