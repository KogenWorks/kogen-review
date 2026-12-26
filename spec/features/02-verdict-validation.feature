Feature: Verdict validation

  @VAL-1
  Scenario: Structural, path-escape, line-range, and single-match path hint validation
    Given a review validation checkout with changed file "sub/widget.go" and an outside symlink target
    When invalid verdicts are validated for bad verdict, non-array findings, float line, blank path, line zero, past-EOF line, blank message, parent escape, symlink escape, and suffix typo "widget.go"
    Then each invalid submission is refused and the suffix typo refusal suggests "sub/widget.go"
    And line bounds, path forms and suggestions hold at their edges

  @VAL-2
  Scenario: Severity agreement, deduplication, and 50-per-severity cap
    Given a review validation checkout with changed file "app.txt"
    When approve with a blocking finding and changes with only note findings are validated
    Then approve names the blocking finding and changes names the note finding and correction route
    When a valid changes submission repeats identical findings and supplies 55 blocking and 52 note findings
    Then duplicates collapse and 50 blocking and 50 note findings are kept with dropped counts 5 and 2
    And every offending location is named and findings differing in any one field are all kept

  @VAL-3
  Scenario: Native cannot_repair requirement on changes and refusal on approve
    Given a review validation checkout with changed file "app.txt"
    When native validate checks approve with cannot_repair, changes without cannot_repair, changes whose blocking finding omits cannot_repair, and changes whose blocking finding includes cannot_repair
    Then only changes with cannot_repair echoed in a blocking finding is accepted
    And cannot_repair counts only in a blocking message and never on approve

  @VAL-4
  Scenario: Requirement evidence for probes, acceptance scenarios, configured checks, merging, retention, and changes quoting
    Given a review validation checkout with passed and failed probes, acceptance scenarios, and configured checks
    When requirement verdicts are validated for unmet approve, evidence none, bad probes, valid exact and ref probes, ambiguous or failed acceptance, valid acceptance, failed or unknown checks, valid check, duplicate merging, dropped prior requirement, and unquoted unmet changes
    Then every invalid requirement citation is refused and every valid citation is accepted with duplicate merging and retention enforced
    And probe, scenario and check citations are judged on every eligibility rule
    And a requirement listed by an accepted approval cannot be dropped after its repair

  @VAL-5
  Scenario: Unread pinned source parts refuse both approve and changes
    Given a review validation checkout reporting two unread pinned source parts
    When native validate checks an otherwise valid approve verdict and changes verdict
    Then both verdicts are refused for unread pinned parts

  @VAL-6
  Scenario: Locked copy obligations require exact rendered facts on approve
    Given a review validation checkout whose Intent declares a locked copy obligation
    When approve is validated without the row, with wrong copy or non-string role, and with exact matching rendered fields
    Then missing and mismatched rendered facts are refused without leaking the expected copy, and exact rendered facts are accepted
    And every locked fact of every obligation is matched exactly and no expected value is echoed
    And the missing row refusal names "Primary CTA copy" and the surface "checkout footer"

  @VAL-7
  Scenario: Design references enforce hashes, view_image opens, and decision-backed accepted differences
    Given a review validation checkout whose Intent declares a design reference with an accepted difference and a kept capture
    When approve is validated with missing row, wrong capture hash, unopened images, unaccepted difference, unbacked decision ID, and decision-backed accepted difference after view_image opens
    Then every unverified or unaccepted case is refused and only the opened, matching, decision-backed approval is accepted
    And only successful image opens and decisions under omissions count

  @VAL-8
  Scenario: DecodeSession rejects trailing JSON data
    Given a valid encoded review session JSON value
    When trailing JSON data is appended and decoded with DecodeSession
    Then DecodeSession fails with an error while the clean session decodes
    And trailing text that is not JSON is rejected too
