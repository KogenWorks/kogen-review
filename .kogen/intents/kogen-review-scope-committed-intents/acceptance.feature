# model: none — the check is a stateless inspection of the candidate diff
# "Keep the native and external review blocking behaviour for the existing `review-block-committed-intents` scenarios, or ensure `kogen`'s suite passes against the updated `kogen-review`."
# Acceptance 2: kogen's release suite lives in another repository and cannot run here; its candidate shape is reproduced below.
@kogen-review-scope-committed-intents
Feature: Scope committed intent path blocking in Review

  Scenario Outline: Acceptance 1 - the <reviewer> review still blocks a path outside the reviewed Intent's package
    Given scope-committed-intents: the Intent "is-even" has a candidate adding ".kogen/intents/sample/notes.md"
    When scope-committed-intents: the <reviewer> review runs
    Then scope-committed-intents: the review blocks ".kogen/intents/sample/notes.md" before any reviewer runs

    Examples:
      | reviewer |
      | native   |
      | external |

  Scenario: Acceptance 2 - the native review approves the reviewed Intent's own acceptance feature
    Given scope-committed-intents: the Intent "is-even" has a candidate adding ".kogen/intents/is-even/acceptance.feature"
    When scope-committed-intents: the native review runs
    Then scope-committed-intents: the candidate is approved after a model request

  Scenario: Acceptance 2 - the external review accepts the reviewed Intent's own acceptance feature
    Given scope-committed-intents: the Intent "is-even" has a candidate adding ".kogen/intents/is-even/acceptance.feature"
    When scope-committed-intents: the external review runs
    Then scope-committed-intents: the candidate reaches the executor without an intent path finding
