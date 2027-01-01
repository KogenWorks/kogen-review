# model: none — payload mode selection is a stateless transformation of a review Input into a MaterialSet
Feature: Diff-first Review payload in kogen-review

  Scenario: Default review payload omits full added file contents and keeps diffs
    Given a multi-file candidate repository with modified, deleted, and added UTF-8 files
    When kogen-review constructs the default review material
    Then the payload includes the diffs for modified and deleted files
    And the payload omits the full raw contents of the added files and points to the checkout

  Scenario: Review recall stays intact with the diff-first payload
    Given a multi-file candidate repository with modified, deleted, and added UTF-8 files
    When kogen-review constructs the default review material
    Then the catalog records every changed, deleted, and added path with its status, mode, object, size, and SHA-256
    And every modified and deleted hunk remains present in the diff

  Scenario: Multi-file diff-first payload is measurably smaller than full-context mode
    Given a multi-file candidate repository with modified, deleted, and added UTF-8 files
    When kogen-review constructs both default diff-first and explicit full-context review material
    Then the diff-first source payload is strictly smaller than the full-context source payload
    And the full-context payload includes the added file contents while the diff-first payload does not
