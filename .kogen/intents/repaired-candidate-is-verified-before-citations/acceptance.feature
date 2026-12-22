Feature: A repaired candidate is verified before its citations are judged
  This feature runs one scripted review of a saved candidate. In the pass under review the
  acceptance scenarios "S" and "T" passed, and both contain the step "a shared step". Every
  approval lists one requirement that cites acceptance evidence. No model is called.

  Scenario: An external repair with an older citation takes two rounds
    Given repaired-candidate-is-verified-before-citations: an "external" reviewer of a candidate whose pass has the scenario "S" passed
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "S"
    And repaired-candidate-is-verified-before-citations: the verification of that change has "S" "passed"
    And repaired-candidate-is-verified-before-citations: the reviewer then approves citing "S"
    When repaired-candidate-is-verified-before-citations: the review runs
    Then repaired-candidate-is-verified-before-citations: the review ends with approve of the last verified tree after 2 rounds and 1 verification
    And repaired-candidate-is-verified-before-citations: no message to the reviewer begins with "Not a valid verdict"

  Scenario: A failed verification reaches the external reviewer and then contradicts its citation
    Given repaired-candidate-is-verified-before-citations: an "external" reviewer of a candidate whose pass has the scenario "S" passed
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "S"
    And repaired-candidate-is-verified-before-citations: the verification of that change has "S" "failed"
    And repaired-candidate-is-verified-before-citations: the reviewer then approves citing "S"
    When repaired-candidate-is-verified-before-citations: the review runs
    Then repaired-candidate-is-verified-before-citations: message 2 to the reviewer carries the results of the failed verification
    And repaired-candidate-is-verified-before-citations: message 2 to the reviewer does not contain "whose result is of tree"
    And repaired-candidate-is-verified-before-citations: message 3 to the reviewer refuses the approval with "which failed on the current tree" after 1 verification

  Scenario: A second external repair is verified although the cited scenario failed before it
    Given repaired-candidate-is-verified-before-citations: an "external" reviewer of a candidate whose pass has the scenario "S" passed
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "S"
    And repaired-candidate-is-verified-before-citations: the verification of that change has "S" "failed"
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "S"
    And repaired-candidate-is-verified-before-citations: the verification of that change has "S" "passed"
    And repaired-candidate-is-verified-before-citations: the reviewer then approves citing "S"
    When repaired-candidate-is-verified-before-citations: the review runs
    Then repaired-candidate-is-verified-before-citations: the review ends with approve of the last verified tree after 3 rounds and 2 verifications
    And repaired-candidate-is-verified-before-citations: no message to the reviewer begins with "Not a valid verdict"

  Scenario: A citation that identifies no scenario is refused at once on a changed tree
    Given repaired-candidate-is-verified-before-citations: an "external" reviewer of a candidate whose pass has the scenario "S" passed
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "no such name"
    And repaired-candidate-is-verified-before-citations: the reviewer then approves citing "a shared step"
    When repaired-candidate-is-verified-before-citations: the review runs
    Then repaired-candidate-is-verified-before-citations: message 2 to the reviewer refuses the approval with "names no scenario of the acceptance result" after 0 verifications
    And repaired-candidate-is-verified-before-citations: message 3 to the reviewer refuses the approval with "which is ambiguous" after 0 verifications

  Scenario: A native reviewer that cites an older result is refused as before
    Given repaired-candidate-is-verified-before-citations: a "native" reviewer of a candidate whose pass has the scenario "S" passed
    And repaired-candidate-is-verified-before-citations: the reviewer changes "app.txt" and approves citing "S"
    When repaired-candidate-is-verified-before-citations: the review runs
    Then repaired-candidate-is-verified-before-citations: message 2 to the reviewer refuses the approval with "whose result is of tree" after 0 verifications
