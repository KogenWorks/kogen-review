Feature: Allow runtime-needed manifest edits in review
  This feature covers the runtime-manifest addition to the shared test support rule in the native reviewer instructions, the one-session external review task, every part task of a review in parts, and the test keeping the rule's manifest list in sync with the changed-support detector.

  Scenario: Native reviewer instructions carry the runtime manifest clause once after the existing sentences
    Given manifest-change-needed-at-runtime: a one-session saved candidate
    When manifest-change-needed-at-runtime: the external review runs
    Then manifest-change-needed-at-runtime: the native reviewer instructions carry the shared test support rule once with the runtime manifest clause after the existing sentences:
      """
      Shared test support: when the review source has a line starting `shared test support changed:` and the approved Intent does not name those paths, repair it: restore each listed shared file byte for byte and move the behaviour the candidate needs into a helper or override beside the candidate's own new test files; when that cannot be done within the Intent, submit changes with a blocking finding naming the path and the line. A path the Intent names is not an issue. Manifest needed at run time: a listed project manifest (Gemfile, Gemfile.lock, package.json, package-lock.json, go.mod, go.sum, mix.exs, mix.lock, pyproject.toml, requirements.txt) need not be restored when the candidate's product code needs the change to build or run, shown by a check or acceptance scenario that fails once the manifest is restored, and the change adds no third-party dependency; record a note naming the path, the line and what failed without it, and do not block. A manifest change that adds a third-party dependency the Intent does not call for, or that only serves tests (test configuration, test paths, test-only dependencies, aliases that change what the test command runs), is handled as above: restore it, or submit a blocking finding.
      """
    And manifest-change-needed-at-runtime: the native reviewer instructions carry the opening "Manifest needed at run time:" once

  Scenario: One-session external review task carries the runtime manifest clause once
    Given manifest-change-needed-at-runtime: a one-session saved candidate
    When manifest-change-needed-at-runtime: the external review runs
    Then manifest-change-needed-at-runtime: the external review approves in one session
    And manifest-change-needed-at-runtime: the one-session external review task carries this runtime manifest clause once:
      """
      Manifest needed at run time: a listed project manifest (Gemfile, Gemfile.lock, package.json, package-lock.json, go.mod, go.sum, mix.exs, mix.lock, pyproject.toml, requirements.txt) need not be restored when the candidate's product code needs the change to build or run, shown by a check or acceptance scenario that fails once the manifest is restored, and the change adds no third-party dependency; record a note naming the path, the line and what failed without it, and do not block. A manifest change that adds a third-party dependency the Intent does not call for, or that only serves tests (test configuration, test paths, test-only dependencies, aliases that change what the test command runs), is handled as above: restore it, or submit a blocking finding.
      """

  Scenario: Every part task of a review in parts carries the runtime manifest clause once
    Given manifest-change-needed-at-runtime: a multi-part saved candidate
    When manifest-change-needed-at-runtime: the external review runs
    Then manifest-change-needed-at-runtime: the external review approves in multiple parts
    And manifest-change-needed-at-runtime: every part task carries this runtime manifest clause once:
      """
      Manifest needed at run time: a listed project manifest (Gemfile, Gemfile.lock, package.json, package-lock.json, go.mod, go.sum, mix.exs, mix.lock, pyproject.toml, requirements.txt) need not be restored when the candidate's product code needs the change to build or run, shown by a check or acceptance scenario that fails once the manifest is restored, and the change adds no third-party dependency; record a note naming the path, the line and what failed without it, and do not block. A manifest change that adds a third-party dependency the Intent does not call for, or that only serves tests (test configuration, test paths, test-only dependencies, aliases that change what the test command runs), is handled as above: restore it, or submit a blocking finding.
      """

  Scenario: The runtime manifest clause names every listed manifest and an unlisted manifest fails the review tests
    Given manifest-change-needed-at-runtime: a temporary copy of this checkout with an extra manifest added to the changed-support manifest set
    When manifest-change-needed-at-runtime: the review package tests run in the temporary copy
    Then manifest-change-needed-at-runtime: the runtime manifest clause names every manifest in the changed-support manifest set
    And manifest-change-needed-at-runtime: the review package tests fail in the temporary copy
