Feature: Reviewers can cite passed configured checks as requirement evidence
  This feature verifies the reviewer policy, submit_review schema, external review task,
  Validate check-evidence rules, green repair feedback, and external check-citing repair flows
  through a scripted Go driver in the contract package. No model is called.

  Scenario: Reviewer instructions, tool schema and external task carry the check evidence rule
    Given review-cites-passed-checks: the reviewer policy and an external review of a candidate
    When review-cites-passed-checks: the policy and external review brief are inspected
    Then review-cites-passed-checks: ReviewerInstructions includes the verbatim RequirementsRule
    And review-cites-passed-checks: submit_review's requirements evidence enum is "test, acceptance, check, probe, none"
    And review-cites-passed-checks: the external review brief includes the verbatim RequirementsRule and "evidence test|acceptance|check|probe|none"

  Scenario: Validate accepts a passed check on the current tree and refuses invalid check citations
    Given review-cites-passed-checks: a candidate whose pass has configured checks "vet" and "go-test"
    When review-cites-passed-checks: Validate checks a passed check, empty checks, a stale native tree, a blank ref, an unknown ref, a nonzero Status, a Failing check, and an unknown evidence kind
    Then review-cites-passed-checks: Validate accepts the passed check on the current tree
    And review-cites-passed-checks: Validate refuses empty checks, stale native tree, blank ref, nonzero Status, and Failing
    And review-cites-passed-checks: Validate refuses the unknown check ref while listing "vet" and "go-test"
    And review-cites-passed-checks: Validate refuses the unknown evidence kind with "test, acceptance, check, probe or none"

  Scenario: An external repair citing a passed check is verified first and green feedback carries check results and the new listedBlock
    Given review-cites-passed-checks: an "external" reviewer of a candidate whose pass has configured checks "vet" and "go-test" passed
    And review-cites-passed-checks: the reviewer changes "app.txt" and approves citing check "go-test"
    And review-cites-passed-checks: the verification of that change has check "go-test" with status 0
    And review-cites-passed-checks: the reviewer then approves citing check "go-test"
    When review-cites-passed-checks: the review runs
    Then review-cites-passed-checks: the review ends with approve of the last verified tree after 2 rounds and 1 verification
    And review-cites-passed-checks: no message to the reviewer begins with "Not a valid verdict"
    And review-cites-passed-checks: message 2 to the reviewer includes "# Check results of the final pass", the pass Results output, and the verbatim listedBlock

  Scenario: A failed check after external repair is refused on the next approval
    Given review-cites-passed-checks: an "external" reviewer of a candidate whose pass has configured checks "vet" and "go-test" passed
    And review-cites-passed-checks: the reviewer changes "app.txt" and approves citing check "go-test"
    And review-cites-passed-checks: the verification of that change has check "go-test" with status 1
    And review-cites-passed-checks: the reviewer then approves citing check "go-test"
    When review-cites-passed-checks: the review runs
    Then review-cites-passed-checks: message 2 to the reviewer carries the failed verification
    And review-cites-passed-checks: message 3 to the reviewer refuses the approval after 1 verification

  Scenario: An unknown check name on an external repair is refused before verification
    Given review-cites-passed-checks: an "external" reviewer of a candidate whose pass has configured checks "vet" and "go-test" passed
    And review-cites-passed-checks: the reviewer changes "app.txt" and approves citing check "no-such-check"
    When review-cites-passed-checks: the review runs
    Then review-cites-passed-checks: message 2 to the reviewer refuses the approval after 0 verifications and lists "vet" and "go-test"

  Scenario: Native green repair feedback includes check results and the new listedBlock
    Given review-cites-passed-checks: a "native" reviewer of a candidate whose pass has configured checks "vet" and "go-test" passed
    And review-cites-passed-checks: the candidate changes externally and the reviewer approves citing test "TestX"
    And review-cites-passed-checks: the verification of that change has check "go-test" with status 0
    And review-cites-passed-checks: the reviewer then approves citing check "go-test"
    When review-cites-passed-checks: the review runs
    Then review-cites-passed-checks: the review ends with approve of the last verified tree after 2 rounds and 1 verification
    And review-cites-passed-checks: message 2 to the reviewer includes "# Check results of the final pass", the pass Results output, and the verbatim listedBlock
