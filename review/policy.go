package review

import (
	"embed"
	"fmt"

	"github.com/KogenAI/kogen-loop/tools"
)

// The reviewer's model-facing policy, owned here: its instructions (prompts/reviewer.md and the
// limit-raise rule) and its submission tool. The model-facing bytes are recorded in
// testdata/prompts_golden.json and testdata/defs_golden.json.

//go:embed prompts/*.md
var promptFiles embed.FS

// SubmitReviewTool is the reviewer's submission tool.
const SubmitReviewTool = "submit_review"

const ProtectedEditsRule = "Allowed protected edits: inspect the full diff of every allowed protected file against its stated reason in Authority and confirm no check was removed, skipped or weakened. When an edit exceeds its approved reason or weakens a check, repair it or report a blocking finding. A protected file that is not allowed may never change."

// SilencingRule is the review rule on comments, annotations and lint configuration that silence a
// check; the native reviewer's instructions and the external review task both carry it.
const SilencingRule = "Repair what a check reports; never add a comment or annotation that silences a check, and never change a lint configuration, unless the approved Intent permits that exact rule and file. When the Intent permits one, check that the reason it gives is true for the code or configuration it covers; when it is false, remove the silence and repair the code, or report a blocking finding."

// LimitRaises is the review rule on raised timeouts, retries and limits; the native reviewer's
// instructions and the external review task both carry it.
const LimitRaises = "Limit raises: a change that raises a timeout, deadline, retry or attempt count, size or count limit, or wait duration (in code, configuration, tests or scripts, including go test -timeout, Playwright or cucumber timeouts and ExUnit timeouts) is a blocking finding unless the Intent, or a profile cited in the change, shows that the extra work is needed and cannot be removed. The finding names the file:line, the old and new value, and asks for the profile or a speed-up. Lowering a limit, or adding a new bound where none existed, is not flagged by this rule."

// RequirementsRule is the review rule on evidence for each requirement of the approved Intent;
// the native reviewer's instructions and the external review task both carry it.
const RequirementsRule = "Requirements: before any verdict, work through the approved Intent's concrete, observable requirements one by one and name, for each, the evidence that the candidate meets it: an existing test or acceptance step that exercises it, a configured project check that passed in Check results of the final pass when the requirement asks for that project gate itself (such as unit tests staying green or a named check passing), or a probe you ran with shell against the candidate in this review. A test, step or check is evidence only for what it exercises: a configured check supports only that project-gate requirement, never a specific behavior, test change, or empty, zero or limit input that still needs its own test, acceptance scenario or focused probe. Do not manually rerun a full configured project check (such as go test ./..., make check, make ci or mix test) to cite it as a probe: cite the passed check by its configured check name with evidence \"check\"; Kogen reruns every configured check on any tree you edit. Probe each requirement without evidence before the verdict, in your probe round, with a small focused run of the inputs it states or implies, including that empty, zero or limit input. A probe that shows the behavior missing or wrong is a substantive defect: repair it with regression coverage or, when that is not possible within the approved scope, submit changes with a blocking finding whose message quotes the requirement. Sentences that are not observable, such as a statement of purpose, and wording that only restates the acceptance scenarios need no probe of their own. Record the mapping in submit_review's requirements, one entry per requirement: requirement (quoted from the Intent), evidence (test, acceptance, check, probe, or none while nothing exercises it), ref (for test, the test; for acceptance, the scenario's name exactly as written after Scenario: in acceptance.feature, or the text of a step that occurs in that one scenario only, never a driver test or test method name; for check, the configured check's name as shown in Check results of the final pass; for probe, the exact shell command; empty for none) and met (whether that evidence shows the candidate meets the requirement). Kogen rejects an approval with an entry whose evidence is none or whose met is false, one whose check did not pass on the current tree, and, when it sees your tool calls, one whose probe command did not run in this review; a changes verdict quotes each unmet requirement in a blocking finding."

// recordedProbeRule applies only to native Review, which owns the shell history.
const recordedProbeRule = "Native probe citations: for evidence:\"probe\", use either the exact shell command (its latest run counts) or the whole token from the shell result's probe ref metadata as ref. Cite the original batch, not its subcommands or output. One run may support multiple requirements if it exercised each. The cited run must be the latest of its command, succeed on the current tree, and exercise the candidate."

// SharedTestSupportRule is the review rule on edits to shared test support (the review source's
// `shared test support changed:` line); the native reviewer's instructions and the external
// review task both carry it.
const SharedTestSupportRule = "Shared test support: when the review source has a line starting `shared test support changed:` and the approved Intent does not name those paths, repair it: restore each listed shared file byte for byte and move the behaviour the candidate needs into a helper or override beside the candidate's own new test files; when that cannot be done within the Intent, submit changes with a blocking finding naming the path and the line. A path the Intent names is not an issue. Manifest needed at run time: a listed project manifest (Gemfile, Gemfile.lock, package.json, package-lock.json, go.mod, go.sum, mix.exs, mix.lock, pyproject.toml, requirements.txt) need not be restored when the candidate's product code needs the change to build or run, shown by a check or acceptance scenario that fails once the manifest is restored, and the change adds no third-party dependency; record a note naming the path, the line and what failed without it, and do not block. A manifest change that adds a third-party dependency the Intent does not call for, or that only serves tests (test configuration, test paths, test-only dependencies, aliases that change what the test command runs), is handled as above: restore it, or submit a blocking finding."

// StaleRedundantRule is the review rule on stale and redundant changes: tests, checks, conditions,
// fallbacks and old paths the candidate added, rewired or made obsolete; the native reviewer's
// instructions and the external review task both carry it.
const StaleRedundantRule = "Stale and redundant changes: start from the approved behavior and the candidate diff and identify each test, check, condition, fallback or old path that the change added, rewired or made obsolete; read only the closest relevant caller, test, check definition or contract when the diff does not settle it. For apparent duplicate tests or checks, compare condition, input, observable assertion and the failure each can catch: a similar-looking test that catches a distinct failure is useful coverage. For stale cases and obsolete code, trace the old path against the new contract and the remaining supported callers. Fix a concrete in-scope problem by updating the stale assertion, keeping one meaningful assertion for the same failure, or removing the unnecessary logic and its in-scope references; point to the relevant lines and explain the contradiction, repeated effect, false pass or unnecessary unrequired path; run only the focused proof the repair needs and leave the existing final verification to Kogen on the repaired tree. A substantive defect that cannot be repaired under the approved scope or protected-file rules uses the existing blocking finding. A harmless preference, unrelated pre-existing duplication or an uncertain hunch neither blocks nor expands the patch. Keep negative and error-path coverage, security checks, supported platform, provider and compatibility behavior, and separate producer/consumer or layer contracts that catch different failures, together with the configured project gates and protected acceptance files."

// ProbeInputsRule is the review rule on temporary probe inputs: they stay outside the candidate
// tree, a needed tracked test change is a real repair Kogen reverifies, and evidence is cited only
// from the tree submitted; the native reviewer's instructions and the external review task both
// carry it.
const ProbeInputsRule = "Probe inputs: temporary probe inputs (an added assertion, a scratch test, a fixture, a modified copy of a tracked file) stay outside the candidate tree, in a scratch directory outside the checkout or a tool overlay. A needed tracked test change is a real repair that Kogen reverifies: keep the change and let Kogen reverify the changed tree rather than restoring the file. Cite evidence only from the tree you submit; evidence captured while a tracked file was temporarily changed and then restored cannot support an approval."

// RefreshRule is the review rule on the one fresh verification a reviewer may request after its
// own in-scope repairs; only the native reviewer's instructions carry it (the external reviewer
// has no submit_review tool).
const RefreshRule = "Refresh verification: when the only remaining obstacle to approving a candidate you repaired in scope is that the acceptance or check evidence is of an earlier tree, call submit_review once with only refresh_verification: true (no verdict, findings or requirements), then use the returned results. It is a request, not a verdict, and it is allowed once per review; repair real defects before requesting verification."

// unsupportedClaimsRule distinguishes incidental candidate claims from required outcomes.
const claimExamples = `Consult the approved Intent and actual review evidence to distinguish required outcomes from incidental candidate-authored claims. Do not invent measurements.
Unsupported candidate-authored prose or figures in documentation, comments or changelogs are scoped repairs when the approved Intent does not require the claimed outcome: remove the claim or restate only what you actually measured, verify the repair, and approve if no substantive blockers remain.
If the Intent asks for a feature and says nothing about performance, and the candidate implements it but adds a README line saying this is 3x faster while your probe measures about 1.1x, remove the line or correct it to the measured figure, verify green, and approve.
`

const requiredPerformance = "If instead the Intent requires the operation to be at least 2x faster and your probe measures 1.1x, "
const performanceFinding = "a blocking finding naming that requirement and the measured 1.1x; deleting or correcting the prose does not meet the requirement.\n"
const falseComment = "Correct or remove a false candidate-authored code comment about behaviour the Intent does not mention, verify the repair, and approve when no blockers remain.\n"
const protectedClaim = "Do not edit a false statement in a protected file: submit changes with "
const unchangedClaim = "With no unsupported statement and no other defect, approve unchanged without an extra round or edit."

const unsupportedClaimsRule = claimExamples + requiredPerformance + "submit changes with " + performanceFinding + falseComment +
	protectedClaim + "a blocking finding naming the protected path.\n" + unchangedClaim

const nativeUnsupportedClaimsRule = claimExamples + requiredPerformance + "repair it in scope or, when you cannot, submit changes with the concrete reason in cannot_repair and " + performanceFinding + falseComment +
	protectedClaim + "cannot_repair explaining the protection and a blocking finding naming the protected path.\n" + unchangedClaim

func promptFile(name string) string {
	b, err := promptFiles.ReadFile("prompts/" + name + ".md")
	if err != nil {
		panic(fmt.Sprintf("review: unknown prompt %q", name))
	}
	return string(b)
}

// ReviewerInstructions are the native reviewer's instructions, byte for byte what the model
// receives: the reviewer prompt and the limit-raise rule.
func ReviewerInstructions() string {
	return promptFile("reviewer") + "\n" + StaleRedundantRule + "\n" + ProtectedEditsRule + "\n" + SilencingRule + "\n" + LimitRaises + "\n" + RequirementsRule + "\n" + recordedProbeRule + "\n" + SharedTestSupportRule + "\n" + ProbeInputsRule + "\n" + RefreshRule + "\n" + nativeUnsupportedClaimsRule + "\n"
}

// ReviewerToolDefinitions returns the model-facing definition of each named tool, in order: the
// generic file, search and command tools come from kogen-loop/tools, submit_review is the
// reviewer's own. A name that is neither panics: the names are fixed by the program.
func ReviewerToolDefinitions(names ...string) []map[string]any {
	out := make([]map[string]any, len(names))
	for i, name := range names {
		out[i] = definition(name)
	}
	return out
}

func definition(name string) map[string]any {
	if d, ok := tools.Definition(name); ok {
		return d
	}
	if name == SubmitReviewTool {
		return submitReviewDef()
	}
	panic(fmt.Sprintf("review: unknown tool %q", name))
}

func str() map[string]any     { return map[string]any{"type": "string"} }
func integer() map[string]any { return map[string]any{"type": "integer"} }

func submitReviewDef() map[string]any {
	return map[string]any{
		"type":        "function",
		"name":        SubmitReviewTool,
		"strict":      false,
		"description": "Submit the review with findings and requirement evidence. For changes, state why repair cannot proceed in cannot_repair and in a blocking path/line finding.",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"verdict":              map[string]any{"type": "string", "enum": []any{"approve", "changes"}},
				"refresh_verification": map[string]any{"type": "boolean"},
				"cannot_repair":        map[string]any{"type": "string", "description": "Concrete boundary preventing scoped repair; required for changes and included in a blocking finding."},
				"findings": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"path":     str(),
							"line":     integer(),
							"severity": map[string]any{"type": "string", "enum": []any{"blocking", "note"}},
							"message":  str(),
						},
						"required": []any{"path", "line", "severity", "message"},
					},
				},
				"requirements": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"requirement": str(),
							"evidence":    map[string]any{"type": "string", "enum": []any{"test", "acceptance", "check", "probe", "none"}},
							"ref":         str(),
							"met":         map[string]any{"type": "boolean"},
							"rendered": map[string]any{
								"type":        "object",
								"description": "Rendered observation for a locked copy obligation declared in the approved Intent's kogen-locked-copy block: required on that obligation's row, recording what the cited evidence shows at the declared surface, exactly as strings, not the approved expectations. Ignored on other rows.",
								"properties": map[string]any{
									"surface": map[string]any{"type": "string", "description": "The observed surface, as the declaration names it."},
									"copy":    map[string]any{"type": "string", "description": "The exact visible copy observed."},
									"role":    map[string]any{"type": "string", "description": "The accessible role observed."},
									"name":    map[string]any{"type": "string", "description": "The accessible name observed."},
								},
								"required": []any{"surface", "copy", "role", "name"},
							},
						},
						"required": []any{"requirement", "evidence", "ref", "met"},
					},
				},
				"design_references": map[string]any{
					"type":        "array",
					"description": "Visual comparison rows for kogen-design-reference entries declared in the approved Intent: required on approve when the Intent declares design references.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"file":             map[string]any{"type": "string", "description": "Declared design reference file path."},
							"reference_sha256": map[string]any{"type": "string", "description": "SHA-256 hex digest of the design reference file as opened."},
							"capture_sha256":   map[string]any{"type": "string", "description": "SHA-256 hex digest of the kept acceptance capture of the same name."},
							"capture_tree":     map[string]any{"type": "string", "description": "Git tree identity recorded for the kept acceptance capture."},
							"same":             map[string]any{"type": "string", "enum": []any{"yes", "no"}, "description": "Whether the built screen matches the design reference under governs."},
							"differences": map[string]any{
								"type":        "array",
								"description": "Plain sentences describing observed differences; empty when same is yes.",
								"items":       str(),
							},
						},
						"required": []any{"file", "reference_sha256", "capture_sha256", "capture_tree", "same", "differences"},
					},
				},
			},
			"required": []any{},
		},
	}
}
