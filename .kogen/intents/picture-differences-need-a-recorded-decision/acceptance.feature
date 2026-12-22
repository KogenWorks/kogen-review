Feature: Picture differences need a recorded decision
  This feature runs one scripted review of a candidate whose approved Intent declares one design
  reference, once with the native and once with an external reviewer. No model is called.

  Scenario: A difference the entry does not accept refuses the approval
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" accepts nothing
    When picture-differences-need-a-recorded-decision: a native and an external reviewer each approve with same "no" and the difference "The icon tile is missing."
    Then picture-differences-need-a-recorded-decision: each approval is refused, naming "a.png" and quoting "The icon tile is missing."
    And picture-differences-need-a-recorded-decision: each refusal says to repair it or to submit changes with a blocking finding

  Scenario: The refusal quotes only the difference that is not accepted
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" accepts the difference "A Search button is shown; the picture has none."
    When picture-differences-need-a-recorded-decision: a native and an external reviewer each approve with the differences "A Search button is shown; the picture has none." and "The icon tile is missing."
    Then picture-differences-need-a-recorded-decision: each approval is refused, naming "a.png" and quoting "The icon tile is missing."
    And picture-differences-need-a-recorded-decision: no refusal quotes "A Search button is shown; the picture has none."

  Scenario: An accepted difference is approved, recorded and shown in the progress
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" accepts the difference "A Search button is shown; the picture has none."
    When picture-differences-need-a-recorded-decision: a native and an external reviewer each approve with that difference, with a line break in place of one space
    Then picture-differences-need-a-recorded-decision: each review ends with approve
    And picture-differences-need-a-recorded-decision: each review record holds the row for "a.png" with same "no" and that difference
    And picture-differences-need-a-recorded-decision: the progress of each review has one accepted difference, the line "kogen: review 1: accepted difference from a.png: A Search button is shown; the picture has none."

  Scenario: A plain string accepts nothing
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" has the plain string "The icon tile is missing." as accepted_differences
    When picture-differences-need-a-recorded-decision: a native and an external reviewer each approve with same "no" and the difference "The icon tile is missing."
    Then picture-differences-need-a-recorded-decision: each approval is refused, naming "a.png" and quoting "The icon tile is missing."

  Scenario: The reviewer is told what a difference means
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" accepts nothing
    When picture-differences-need-a-recorded-decision: a native and an external review of it start
    Then picture-differences-need-a-recorded-decision: the material of each review contains the text
      """
      For each kogen-design-reference entry, open both the reference file and the kept acceptance capture of the same name with view_image and compare them part by part: every element, its place, size, spacing, colour, text weight and icon. Within governs, everything the reference shows is required, and an element the reference does not show is a difference. Submit a comparison row in submit_review's design_references (file, reference_sha256, capture_sha256, capture_tree, same, differences) and list every difference you see within governs. Do not list sample data (names, counts, dates), the device's own status bar, or content that neither picture shows. When the entry's accepted_differences names a difference, write it with the exact words of its difference field. Every other difference is a defect, also when another sentence of the Intent or the existing code explains it: repair it, or submit changes with a blocking finding that names it. An approve verdict that lists any other difference is refused.
      """

  Scenario: Every difference that is not accepted reaches the reviewer whole
    Given picture-differences-need-a-recorded-decision: an approved Intent whose entry for "a.png" accepts nothing
    When picture-differences-need-a-recorded-decision: a native and an external reviewer each approve with 12 differences of more than 300 characters each
    Then picture-differences-need-a-recorded-decision: each refusal quotes every one of these differences whole
