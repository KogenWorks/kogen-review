Feature: Emit review_account event on Independent.Review
  This feature verifies that every return of Independent.Review emits one
  review_account event through Env.Event built from the Account already
  computed on return, leaving review-<n>.json and other outputs unchanged.

  Scenario: An approval after one repair round emits one review_account event with its spend and effect
    Given review-account-is-recorded: the native review driver is built
    And review-account-is-recorded: a scripted native review with attempt spend 4 requests, 4000 input, 1000 cached, 500 output tokens and 2000 ms wall time
    And review-account-is-recorded: the reviewer edits two files adding 30 lines and deleting 5 lines, fails the first verification, and approves on the second verification
    When review-account-is-recorded: the scripted native review run executes
    Then review-account-is-recorded: review 1 ended with verdict "approve" and no stop
    And review-account-is-recorded: the run emitted 1 "review_account" event
    And review-account-is-recorded: review_account event 1 has review 1, repair_rounds 1, files_changed 2, lines_added 30 and lines_deleted 5
    And review-account-is-recorded: review_account event 1 has review 1, spend requests 2, input 3000, cached 1000, output 300 and wall_ms equal to review 1 Result.Account
    And review-account-is-recorded: review_account event 1 matches review 1 Result.Account across spend, attempt, share, repair_rounds and effect
    And review-account-is-recorded: the run emitted 2 "review" events and wrote review-1.json without account fields

  Scenario: A blocking changes verdict emits one review_account event with its blocker effect
    Given review-account-is-recorded: the native review driver is built
    And review-account-is-recorded: a scripted native review that returns a blocking changes verdict on "app.txt" line 1
    When review-account-is-recorded: the scripted native review run executes
    Then review-account-is-recorded: review 1 ended with verdict "changes" and stop "candidate/review_blocked"
    And review-account-is-recorded: the run emitted 1 "review_account" event
    And review-account-is-recorded: review_account event 1 has review 1, spend requests 1, blockers 1 and first_tree_green false
    And review-account-is-recorded: review_account event 1 matches review 1 Result.Account across spend, attempt, share, repair_rounds and effect

  Scenario: A review ended by an invalid verdict emits one review_account event without review-1.json
    Given review-account-is-recorded: the native review driver is built
    And review-account-is-recorded: a scripted native review that ends with an invalid verdict after 2 prose-only responses
    When review-account-is-recorded: the scripted native review run executes
    Then review-account-is-recorded: review 1 ended with verdict "invalid" and stop "candidate/review_invalid"
    And review-account-is-recorded: review-1.json was not written
    And review-account-is-recorded: the run emitted 1 "review_account" event
    And review-account-is-recorded: review_account event 1 has review 1, spend requests 2, input 3000, cached 1000, output 300 and wall_ms equal to review 1 Result.Account
    And review-account-is-recorded: review_account event 1 matches review 1 Result.Account across spend, attempt, share, repair_rounds and effect

  Scenario: A review stopped by an error emits one review_account event with spend and effect so far
    Given review-account-is-recorded: the native review driver is built
    And review-account-is-recorded: a scripted native review that edits "app.txt" adding 2 lines and deleting 1 line and then fails on request 2
    When review-account-is-recorded: the scripted native review run executes
    Then review-account-is-recorded: review 1 ended with verdict "error" and stop "provider/scripted_failure"
    And review-account-is-recorded: review-1.json was not written
    And review-account-is-recorded: the run emitted 1 "review_account" event
    And review-account-is-recorded: review_account event 1 has review 1, repair_rounds 0, files_changed 1, lines_added 2 and lines_deleted 1
    And review-account-is-recorded: review_account event 1 has review 1, spend requests 2, input 1500, cached 500, output 150 and wall_ms equal to review 1 Result.Account
    And review-account-is-recorded: review_account event 1 matches review 1 Result.Account across spend, attempt, share, repair_rounds and effect

  Scenario: Two reviews in one run emit two review_account events numbered 1 and 2
    Given review-account-is-recorded: the native review driver is built
    And review-account-is-recorded: a scripted native review run with two approving reviews numbered 1 and 2
    When review-account-is-recorded: the scripted native review run executes
    Then review-account-is-recorded: review 1 ended with verdict "approve" and no stop
    And review-account-is-recorded: review 2 ended with verdict "approve" and no stop
    And review-account-is-recorded: the run emitted 2 "review_account" events
    And review-account-is-recorded: review_account event 1 matches review 1 Result.Account across spend, attempt, share, repair_rounds and effect
    And review-account-is-recorded: review_account event 2 matches review 2 Result.Account across spend, attempt, share, repair_rounds and effect
