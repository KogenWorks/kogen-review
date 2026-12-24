Feature: A screen review runs no simulator
  This feature pins what the reviewer is asked when it reviews a screen change.

  Scenario: screen-review-runs-no-simulator: the built-in reviewer is told to run no simulator on a screen review
    Given screen-review-runs-no-simulator: made-up projects with and without a design reference and an executable screen script
    When screen-review-runs-no-simulator: a stand-in built-in reviewer is given the review of each project
    Then screen-review-runs-no-simulator: the task of the screen review holds this block:
      """
      # Screen review
      The verification pass you were given ran the acceptance scenarios and the checks and kept the captures. Judge the screen from the approved picture, the kept capture and the source. Run no acceptance scenario, no UI test, no simulator command and no full test suite. Cite the passed scenario or the source as evidence. After a repair, verification runs outside this review.
      """
    And screen-review-runs-no-simulator: every other review gets its task without the block, byte for byte the same

  Scenario: screen-review-runs-no-simulator: an external reviewer is told to run no simulator on a screen review
    Given screen-review-runs-no-simulator: made-up projects with and without a design reference and an executable screen script
    When screen-review-runs-no-simulator: a stand-in external reviewer is given the review of each project, in one prompt and in parts
    Then screen-review-runs-no-simulator: the task of the screen review holds this block:
      """
      # Screen review
      The verification pass you were given ran the acceptance scenarios and the checks and kept the captures. Judge the screen from the approved picture, the kept capture and the source. Run no acceptance scenario, no UI test, no simulator command and no full test suite. Cite the passed scenario or the source as evidence. After a repair, verification runs outside this review.
      """
    And screen-review-runs-no-simulator: every other review gets its task without the block, byte for byte the same
