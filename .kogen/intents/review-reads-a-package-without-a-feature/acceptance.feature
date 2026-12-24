Feature: Review reads a package without an acceptance feature
  This feature checks the review material of a candidate that removes a file, built with the Intent's feature absent, unreadable and readable.

  Scenario: A pure removal is reviewable and only an absent feature counts as absent
    Given review-reads-a-package-without-a-feature: a candidate of a pure removal
    When review-reads-a-package-without-a-feature: the review material is built with the feature absent, unreadable and readable
    Then review-reads-a-package-without-a-feature: with the feature absent the material is built and its acceptance section is "This Intent has no acceptance scenarios: it is a pure removal verified by its one-time proofs."
    Then review-reads-a-package-without-a-feature: with the feature unreadable the material fails
    Then review-reads-a-package-without-a-feature: with the feature readable the authority contains "# acceptance.feature\n\nFeature: test\n\n\n# Project instructions (README.md)\n\nREADME body\n\n\n"
