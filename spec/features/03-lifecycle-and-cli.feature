Feature: Review lifecycle and standalone CLI

  @LIF-1
  Scenario: Native review approves unchanged green candidate and stops on valid changes verdict
    Given a native review harness on a green candidate
    When the reviewer approves unchanged and in a second run submits changes with cannot_repair in a blocking finding
    Then the approval succeeds with 0 repairs, first_tree_green true, 1 request, and review-1.json written
    And the changes run stops with candidate/review_blocked and records the blocker in Account
    And every blocker of a changes verdict is recorded in Account

  @LIF-2
  Scenario: Native repair triggers external verification before approval and refresh_verification runs once
    Given a native review harness on a green candidate
    When the reviewer edits "app.txt" and submits approve, fails verification once, then repairs and approves
    Then Env.Verify runs for both edited trees, approval succeeds with 1 repair, and the final tree matches the verified repair
    When a reviewer uses refresh_verification on an unchanged tree, then after an edit twice
    Then unchanged and second refresh_verification calls are refused while the single changed refresh verifies once

  @LIF-3
  Scenario: Native rejection allowance, prose reminder caps, and working-context reset
    Given a native review harness on a green candidate
    When four invalid verdicts are submitted, when two consecutive prose turns occur, and when three non-consecutive prose turns occur
    Then each run stops with candidate/review_invalid carrying reasons rejected_verdict_exhausted, no_tool_reminder_exhausted, and no_tool_reminder_cap
    When Env.Request refuses the first request with candidate/context_budget_exceeded and succeeds after reset
    Then review-1-window-1.json is archived, a reset handoff is sent, and the review completes cleanly
    And the allowances permit three refusals and three separated prose turns
    And each refused request resets once, with a small handoff that keeps undelivered feedback

  @LIF-4
  Scenario: Native Resume reopens a blocked review and refuses invalid checkpoints
    Given a native review harness with a blocked StageReviewVerify checkpoint
    When Independent.Resume runs and the reopened reviewer approves after fresh verification
    Then Env.Verify runs fresh, the original blocking finding is returned, and the review approves
    And Independent.Resume refuses a nil checkpoint and malformed session JSON with resume_refused

  @LIF-5
  Scenario: External single-session review records custody, rejects builder session reuse, and refuses Resume
    Given an external review harness on a green candidate
    When External.Review runs with a distinct session, then with the builder's session ID, and External.Resume is called
    Then the distinct session approves with delivered review-1-material.json custody
    And builder session reuse fails with executor protocol error and External.Resume refuses with resume capability none

  @LIF-6
  Scenario: External multi-part splitting, mandatory-size refusal, and large generated-file verification
    Given an external review harness with a low prompt limit and a large multi-file candidate
    When External.Review runs over a multi-part candidate and over an oversized mandatory authority
    Then the multi-part review writes ordered part files and approves across multiple sessions, while oversized authority stops with candidate/context_budget_exceeded before starting any session
    When a large generated file matches its configured command versus mismatches its configured command
    Then identical regeneration summarizes the file by SHA-256 and mismatched regeneration stops with candidate/review_blocked before any session starts
    And the parts carry the whole review source in order, one per session, and each prompt fits
    And less than 6000 bytes of room for source stops the review and more does not
    And only large files marked in their first five lines with configured commands are regenerated in a scratch copy

  @LIF-7
  Scenario: Standalone CLI refuses usage errors and invalid or escaped checkout inputs
    Given the compiled kogen-review binary
    When invoked with missing required flags, extra positional arg, parent-traversal slug, symlinked outside intent, missing intent beside a present acceptance feature, missing acceptance feature, invalid project.yaml, and unknown start commit
    Then every invocation exits 2 with empty stdout, usage or kogen-review error on stderr, and creates no temporary run folder

  @LIF-8
  Scenario: Standalone CLI runs initial verification before model calls and enforces unverified-repair refusal
    Given the compiled kogen-review binary and a loopback provider
    When invoked on checkouts with no checks and with a failing check
    Then both exit 1 with verification error JSON, initial-verification.json states no_checks and failed, and zero provider requests
    When invoked on a passing checkout where the reviewer approves unchanged versus edits a file before approving
    Then unchanged approval exits 0 with verdict approve and edited approval exits 1 with review/repair_unverified and submitted metadata retained
    And initial verification is on disk before the first provider request
