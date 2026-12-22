Feature: A repaired screen is captured and compared
  This feature runs one scripted review of a candidate whose approved Intent declares one design
  reference. The first pass keeps a capture of a.png. Each verification of an edited tree keeps
  another capture of it, with another path, SHA-256 and tree. No model is called.

  Scenario: An external reviewer's repair is verified and its new capture is returned
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: an external reviewer edits "app.txt" and approves with a row for the old capture
    Then repaired-screen-is-captured-and-compared: the edited tree was verified 1 time before the reviewer was asked again
    And repaired-screen-is-captured-and-compared: the text after that approval names the path, SHA-256 and tree of the new capture
    And repaired-screen-is-captured-and-compared: that text repeats the design-reference instruction of the opening with the new capture

  Scenario: An external approval with a row for the new capture ends the review
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: an external reviewer edits "app.txt", approves with a row for the old capture and then approves with a row for the new capture
    Then repaired-screen-is-captured-and-compared: the review ends with approve on the edited tree
    And repaired-screen-is-captured-and-compared: the review record holds the row for the new capture

  Scenario: The hash of the old capture is refused after the verification
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: an external reviewer edits "app.txt", approves with a row for the old capture and then approves with the SHA-256 of the old capture and the tree of the new one
    Then repaired-screen-is-captured-and-compared: only the second approval is refused
    And repaired-screen-is-captured-and-compared: the refusal names the path, SHA-256 and tree of the new capture

  Scenario: A native reviewer that repaired the screen compares the new capture before the review ends
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: a native reviewer edits "app.txt", approves with a row for the old capture, opens the new capture and approves with its row
    Then repaired-screen-is-captured-and-compared: the review did not end with the first approval
    And repaired-screen-is-captured-and-compared: the text after that approval names the path, SHA-256 and tree of the new capture
    And repaired-screen-is-captured-and-compared: the review ends with approve on the edited tree
    And repaired-screen-is-captured-and-compared: the review record holds the row for the new capture

  Scenario: The answer to a refresh request names the new capture
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: a native reviewer edits "app.txt" and requests a fresh verification
    Then repaired-screen-is-captured-and-compared: the answer to the request names the path, SHA-256 and tree of the new capture
    And repaired-screen-is-captured-and-compared: that text repeats the design-reference instruction of the opening with the new capture

  Scenario: A wrong capture hash on an unedited candidate is refused with the kept capture
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    When repaired-screen-is-captured-and-compared: an external reviewer approves the unedited candidate with a wrong capture SHA-256
    Then repaired-screen-is-captured-and-compared: the refusal names the path, SHA-256 and tree of the kept capture

  Scenario: A wrong capture tree is refused with the kept capture, whole when its path is long
    Given repaired-screen-is-captured-and-compared: a candidate with a design reference and a kept capture of "a.png"
    And repaired-screen-is-captured-and-compared: the path of the kept capture is longer than 300 characters
    When repaired-screen-is-captured-and-compared: an external reviewer approves the unedited candidate with a wrong capture tree
    Then repaired-screen-is-captured-and-compared: the refusal names the path, SHA-256 and tree of the kept capture
