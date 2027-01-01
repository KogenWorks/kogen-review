Feature: Review reads the living specification

  This feature puts the living Quint models and Gherkin features into the review materials.

  Scenario: An ordinary review reads every living model and feature
    Given review-living-spec-quint: a committed project with these files
      | path                                     | content                  |
      | app.txt                                  | before                   |
      | .kogen/intents/sample/acceptance.feature | Feature: sample          |
      | spec/quint/custody.qnt                   | module custody_living {} |
      | spec/quint/turns.qnt                     | module turns_living {}   |
      | spec/features/review.feature             | Feature: living review   |
      | spec/features/verdict.feature            | Feature: living verdict  |
      | spec/features/STEPS.md                   | living step notes        |
    And review-living-spec-quint: a candidate that changes only "app.txt"
    When review-living-spec-quint: the review material is built for an Intent of kind "ordinary"
    Then review-living-spec-quint: the review materials contain "module custody_living {}"
    And review-living-spec-quint: the review materials contain "module turns_living {}"
    And review-living-spec-quint: the review materials contain "Feature: living review"
    And review-living-spec-quint: the review materials contain "Feature: living verdict"
    And review-living-spec-quint: the review materials do not contain "living step notes"

  Scenario: A request review reads the living models and features
    Given review-living-spec-quint: a committed project with these files
      | path                         | content                  |
      | app.txt                      | before                   |
      | spec/quint/custody.qnt       | module custody_living {} |
      | spec/features/review.feature | Feature: living review   |
    And review-living-spec-quint: a candidate that changes only "app.txt"
    When review-living-spec-quint: the review material is built for an Intent of kind "request"
    Then review-living-spec-quint: the review materials contain "module custody_living {}"
    And review-living-spec-quint: the review materials contain "Feature: living review"

  Scenario: Committed model files stay out of the review materials
    Given review-living-spec-quint: a committed project with these files
      | path                            | content                          |
      | app.txt                         | before                           |
      | spec/quint/turns.qnt            | module turns_living {}           |
      | .kogen/intents/sample/model.qnt | module committed_intent_model {} |
      | .kogen/models/sample/model.qnt  | module committed_cached_model {} |
    And review-living-spec-quint: a candidate that changes only "app.txt"
    When review-living-spec-quint: the review material is built for an Intent of kind "ordinary"
    Then review-living-spec-quint: the review materials do not contain "module committed_intent_model {}"
    And review-living-spec-quint: the review materials do not contain "module committed_cached_model {}"
    And review-living-spec-quint: the review materials contain "module turns_living {}"
