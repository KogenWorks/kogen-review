# model: none — the change only orders the messages of one review request; no new state or concurrency
# Acceptance 1, "Review prompt cache hit rate rises above `85%` on multi-round runs.", cannot be run:
# the hit rate is reported by a live model provider over completed runs. The first scenario checks
# its precondition, that the opening of the review prompt is byte-identical across rounds.
# Acceptance 2: "Review verdict accuracy and output format remain unchanged."
Feature: Reuse the review prompt prefix across rounds

  Scenario: Review rounds with different diffs share the system prompt and repository context prefix
    Given reuse-prompt-prefix: a repository with review knowledge and two rounds of different changes
    When reuse-prompt-prefix: each round is reviewed
    Then reuse-prompt-prefix: both rounds send byte-identical instructions and tools
    And reuse-prompt-prefix: the messages shared by both rounds include the Intent and the review knowledge
    And reuse-prompt-prefix: each round's diff and check findings come after the shared messages

  Scenario: Verdicts and their format are unchanged
    Given reuse-prompt-prefix: a repository with review knowledge and two rounds of different changes
    When reuse-prompt-prefix: each round is reviewed
    Then reuse-prompt-prefix: the first round reports approve with no findings
    And reuse-prompt-prefix: the second round stops as blocked with its blocking finding as submitted
