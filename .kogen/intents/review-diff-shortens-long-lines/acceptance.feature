Feature: Show a very long changed line by its changes

  Scenario: One changed entry of a one-line file
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '-"k900":900'
    And review-diff-shortens-long-lines: the source holds the line '+"k900":901'
    And review-diff-shortens-long-lines: the block of "catalog.json" opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario: Only a space is added after one colon
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900": 900' in "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '-"k900":900'
    And review-diff-shortens-long-lines: the source holds the line '+"k900": 900'
    And review-diff-shortens-long-lines: the block of "catalog.json" opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario: Two changed entries far apart
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    And review-diff-shortens-long-lines: the candidate changes '"k2100":2100' to '"k2100":2101' in "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '-"k900":900'
    And review-diff-shortens-long-lines: the source holds the line '+"k900":901'
    And review-diff-shortens-long-lines: the source holds the line '-"k2100":2100'
    And review-diff-shortens-long-lines: the source holds the line '+"k2100":2101'
    And review-diff-shortens-long-lines: between the changed entries '"k900":900' and '"k2100":2100' the source keeps the first 200 and the last 200 bytes of the unchanged text and says that 14990 bytes are left out
    And review-diff-shortens-long-lines: the block of "catalog.json" opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario: The change also adds a final newline
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    And review-diff-shortens-long-lines: the candidate adds a final newline to "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '+"k900":901'
    And review-diff-shortens-long-lines: the source states that only the "removed" side had no newline at its end
    And review-diff-shortens-long-lines: the block of "catalog.json" opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario: The change also removes the final newline
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries and a final newline
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    And review-diff-shortens-long-lines: the candidate removes the final newline of "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '+"k900":901'
    And review-diff-shortens-long-lines: the source states that only the "added" side had no newline at its end
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario: The changed path is also renamed
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    And review-diff-shortens-long-lines: the candidate renames "catalog.json" to "data/index.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line "rename from catalog.json"
    And review-diff-shortens-long-lines: the source holds the line '-"k900":900'
    And review-diff-shortens-long-lines: the source holds the line '+"k900":901'
    And review-diff-shortens-long-lines: the block of "data/index.json" opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the source is under 5000 bytes

  Scenario Outline: Line ends change in a hunk without a long line: <change>
    Given review-diff-shortens-long-lines: "app.js" is a line of 8000 bytes, ten short lines and the lines "<old lines>"
    And review-diff-shortens-long-lines: the candidate changes '"v100":100' to '"v100":101' in "app.js"
    And review-diff-shortens-long-lines: the candidate makes the last lines of "app.js" "<new lines>"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line '-"v100":100'
    And review-diff-shortens-long-lines: the source holds the line '+"v100":101'
    And review-diff-shortens-long-lines: the source does not hold the long line of "app.js"
    And review-diff-shortens-long-lines: the source holds the lines "<shown>" in this order
    And review-diff-shortens-long-lines: the source is under 5000 bytes

    Examples:
      | change | old lines                | new lines                | shown                                               |
      | joined | // disabled; ⏎ revoke(); | // disabled;revoke();    | -// disabled; ⏎ -revoke(); ⏎ +// disabled;revoke(); |
      | split  | // disabled;revoke();    | // disabled; ⏎ revoke(); | -// disabled;revoke(); ⏎ +// disabled; ⏎ +revoke(); |
      | moved  | alpha ⏎ beta gamma       | alpha beta ⏎ gamma       | -alpha ⏎ -beta gamma ⏎ +alpha beta ⏎ +gamma         |

  Scenario: Joined lines in the hunk of a long line stay the line diff
    Given review-diff-shortens-long-lines: "app.js" is a line of 8000 bytes, no short lines and the lines "// disabled; ⏎ revoke();"
    And review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate makes the last lines of "app.js" "// disabled;revoke();"
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the lines "-// disabled; ⏎ -revoke(); ⏎ +// disabled;revoke();" in this order
    And review-diff-shortens-long-lines: the source holds the line '+"k900":901'

  Scenario: Another hunk of the same file stays byte for byte the line diff
    Given review-diff-shortens-long-lines: "app.js" is a line of 8000 bytes, ten short lines and a line of 3000 bytes
    And review-diff-shortens-long-lines: the candidate changes '"v100":100' to '"v100":101' in "app.js"
    And review-diff-shortens-long-lines: the candidate changes '"w100":100' to '"w100":101' in "app.js"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the last hunk of the line diff of "app.js" byte for byte
    And review-diff-shortens-long-lines: the source holds the line '+"v100":101'

  Scenario: A line of 4096 bytes is not a long line, one of 4097 bytes is
    Given review-diff-shortens-long-lines: "at.js" is a line of 4096 bytes
    And review-diff-shortens-long-lines: "over.js" is a line of 4097 bytes
    And review-diff-shortens-long-lines: the candidate changes '"v100":100' to '"v100":101' in "at.js"
    And review-diff-shortens-long-lines: the candidate changes '"v100":100' to '"v100":101' in "over.js"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the source holds the line diff of "at.js" byte for byte
    And review-diff-shortens-long-lines: the source does not hold the long line of "over.js"
    And review-diff-shortens-long-lines: the source holds the line '+"v100":101'

  Scenario: Hunks that pieces do not make smaller stay the line diff
    Given review-diff-shortens-long-lines: "old.js" is a line of 8000 bytes
    And review-diff-shortens-long-lines: "words.txt" is a line of 8000 bytes without a bracket, comma or semicolon
    And review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate deletes "old.js"
    And review-diff-shortens-long-lines: the candidate changes "word" to "term" in "words.txt"
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in "catalog.json"
    When review-diff-shortens-long-lines: the review source is made
    Then review-diff-shortens-long-lines: the block of "old.js" is the line diff byte for byte
    And review-diff-shortens-long-lines: the block of "words.txt" is the line diff byte for byte
    And review-diff-shortens-long-lines: the source holds the line '+"k900":901'

  Scenario: A review cut into parts still finds the block of every path
    Given review-diff-shortens-long-lines: 40 files are each one line with 3000 entries
    And review-diff-shortens-long-lines: the candidate changes '"k900":900' to '"k900":901' in each of them
    When review-diff-shortens-long-lines: an external review with room for 9000 bytes in a prompt is made
    Then review-diff-shortens-long-lines: the review has more than one part
    And review-diff-shortens-long-lines: the block of each file holds '-"k900":900' and '+"k900":901' and not the whole line
    And review-diff-shortens-long-lines: the block of each file is whole in exactly one part
    And review-diff-shortens-long-lines: the parts put together equal the source

  Scenario: Changes made after delivery are shown by the same rule
    Given review-diff-shortens-long-lines: "catalog.json" is one line with 3000 entries
    And review-diff-shortens-long-lines: "notes.txt" is the line "first"
    And review-diff-shortens-long-lines: the candidate changes '"k0":0' to '"k0":5' in "catalog.json"
    When review-diff-shortens-long-lines: after delivery to the native reviewer '"k900":900' becomes '"k900":901' in "catalog.json" and "first" becomes "second" in "notes.txt"
    Then review-diff-shortens-long-lines: the returned section lists the changed paths "catalog.json, notes.txt"
    And review-diff-shortens-long-lines: the returned section holds the lines '-"k900":900' and '+"k900":901'
    And review-diff-shortens-long-lines: the returned section holds the lines "-first" and "+second"
    And review-diff-shortens-long-lines: the block of "catalog.json" in the returned section opens with one sentence saying that long unchanged text is shortened and that the checkout holds the full text
    And review-diff-shortens-long-lines: the returned section is under 5000 bytes
