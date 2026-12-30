Feature: Drop removed providers from kogen-review
  This feature verifies that kogen-review no longer offers the -base-url option, does not forward
  a role base address, and that no removed provider or -base-url option remains outside earlier
  Intent records.

  Scenario: kogen-review rejects -base-url as an unknown option
    When kogen-review-only-three-providers: kogen-review is built and run with "-base-url http://127.0.0.1:1/v1"
    Then kogen-review-only-three-providers: the exit code is 2, stdout is empty, and stderr reports "-base-url" as an undefined flag without listing it in usage

  Scenario: ProviderRole does not forward a role base address
    When kogen-review-only-three-providers: a compiled probe calls review.ProviderRole with Provider "chatgpt", Model "m", Effort "high", and BaseURL "http://127.0.0.1:9999/v1"
    Then kogen-review-only-three-providers: the returned role keeps Provider "chatgpt", Model "m", Effort "high" and has an empty BaseURL

  Scenario: No removed provider or base-url option remains outside earlier Intent records
    When kogen-review-only-three-providers: the checkout outside ".kogen/intents" is scanned for:
      | supergrok |
      | openai-compatible |
      | messages-compatible |
      | -base-url |
    Then kogen-review-only-three-providers: no file matches any of those terms
    And kogen-review-only-three-providers: "BaseURL" does not appear in "cmd", "review", or "features/steps/review-cli-role-flag-forwarding__steps.js"
