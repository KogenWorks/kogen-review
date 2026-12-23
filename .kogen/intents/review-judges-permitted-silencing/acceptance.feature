Feature: Review judges a permitted silencing
  This feature covers the one rule on silenced checks in every text that tells a reviewer what to do.
  Each SHA-256 is that of the same text at commit 926103c513422e04f65423bbe9d3110b57600f84.

  Background:
    Given review-judges-permitted-silencing: the first sentence of the rule is:
      """
      Repair what a check reports; never add a comment or annotation that silences a check, and never change a lint configuration, unless the approved Intent permits that exact rule and file.
      """
    And review-judges-permitted-silencing: the second sentence of the rule is:
      """
      When the Intent permits one, check that the reason it gives is true for the code or configuration it covers; when it is false, remove the silence and repair the code, or report a blocking finding.
      """

  Scenario: A native reviewer's instructions carry the rule
    When review-judges-permitted-silencing: a native reviewer reviews a saved candidate
    Then review-judges-permitted-silencing: every text given to the reviewer contains each sentence exactly once
    And review-judges-permitted-silencing: in every text the two sentences are one line directly before the line starting "Limit raises:"
    And review-judges-permitted-silencing: with that line taken out every text has the SHA-256 it had before this change, "0416566c3053b74644464b04d737ecc92906bf8c9a948b4b8911b96333dbd009"

  Scenario: The on_demand instructions carry the rule
    When review-judges-permitted-silencing: the native instructions are asked for in the on_demand reading mode
    Then review-judges-permitted-silencing: every text given to the reviewer contains each sentence exactly once
    And review-judges-permitted-silencing: in every text the two sentences are one line directly before the line starting "Limit raises:"
    And review-judges-permitted-silencing: with that line taken out every text has the SHA-256 it had before this change, "45cee9434aa31bbc3421eba2d56835ad18b55fdb59c17e606a55d86f0310a2ac"

  Scenario: The task of an external review in one session carries the rule
    When review-judges-permitted-silencing: an external reviewer reviews a saved candidate that fits one session
    Then review-judges-permitted-silencing: every text given to the reviewer contains each sentence exactly once
    And review-judges-permitted-silencing: in every text the two sentences are one line directly before the line starting "Limit raises:"
    And review-judges-permitted-silencing: with that line taken out every text has the SHA-256 it had before this change, "91e0e8a64f9fd79125071d13b963ae0325288afb97f03a2ab8f6468574895ae1"

  Scenario: The task of every part of an external review carries the rule
    When review-judges-permitted-silencing: an external reviewer reviews a saved candidate that needs several parts
    Then review-judges-permitted-silencing: every text given to the reviewer contains each sentence exactly once
    And review-judges-permitted-silencing: in every text the two sentences are one line directly before the line starting "Limit raises:"
    And review-judges-permitted-silencing: with that line taken out every text has the SHA-256 it had before this change, "911556a0323d86dec7ed4a90b5fbdf156b49b5f67e53fb3684b2262aeebe7f24"
