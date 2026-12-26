Feature: A living review spec is checked by every Build
  This feature adds an offline living specification under spec and registers its check.

  Scenario: The living spec is delivered with its prose, scenarios and runner
    Given living-spec-checked-by-every-build: the checkout of this repository
    Then living-spec-checked-by-every-build: "spec/README.md" names:
      | review                                    |
      | cmd/kogen-review                          |
      | spec/prose                                |
      | spec/features                             |
      | sh spec/check.sh                          |
      | contract/testdata/quint/review_replay.qnt |
      | TestQuintReplay                           |
    And living-spec-checked-by-every-build: the feature files hold 23 scenarios, one file per prose file:
      | prose file                              | series | last |
      | spec/prose/01-material-and-authority.md | MAT    | 7    |
      | spec/prose/02-verdict-validation.md     | VAL    | 8    |
      | spec/prose/03-lifecycle-and-cli.md      | LIF    | 8    |
    And living-spec-checked-by-every-build: every Go file under "spec" is tagged "//go:build spec" and has no other comment
    And living-spec-checked-by-every-build: "spec/check.sh" is executable
    And living-spec-checked-by-every-build: "go.mod" has SHA-256 "69119a8c6e4ed32225b568e6ba5b332cb745b843b4e6a7ff852df6bedec0e25b"
    And living-spec-checked-by-every-build: "go.sum" has SHA-256 "a5eff6f4cbfd7dfe58d9cfe5422a54c24f62c416ae0d46adac43f124204c5bf5"

  Scenario: The spec check is registered by inserting two lines
    Given living-spec-checked-by-every-build: the checkout of this repository
    Then living-spec-checked-by-every-build: ".kogen/project.yaml" has SHA-256 "8d69c6052fb743cc91fda9eb509678b3ec3aaddfdc149667d7fab98d4d312270"

  Scenario: The spec check runs offline and passes
    Given living-spec-checked-by-every-build: the checkout of this repository
    When living-spec-checked-by-every-build: "sh spec/check.sh" runs offline in a copy of the checkout with a fresh TMPDIR
    Then living-spec-checked-by-every-build: it exits 0
    And living-spec-checked-by-every-build: it vetted the package "spec"
    And living-spec-checked-by-every-build: it built the command "cmd/kogen-review" under TMPDIR
    And living-spec-checked-by-every-build: it built the test binary of "spec" under TMPDIR
    And living-spec-checked-by-every-build: "spec/check.sh" passes "-test.count=1"

  Scenario: The spec check refuses each kind of defect
    Given living-spec-checked-by-every-build: the checkout of this repository
    Then living-spec-checked-by-every-build: an unchanged copy passes the spec check
    And living-spec-checked-by-every-build: the spec check fails on a parse error
    And living-spec-checked-by-every-build: the spec check fails on a scenario without Then
    And living-spec-checked-by-every-build: the spec check fails on an unbound step in any feature file
    And living-spec-checked-by-every-build: the spec check fails on an unused binding
    And living-spec-checked-by-every-build: the spec check fails when "Knowledge for the Review phase" in the package "review" becomes "Knowledge for the Study phase"
