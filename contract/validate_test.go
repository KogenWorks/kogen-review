package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

func decodeArgs(t *testing.T, text string) map[string]any {
	t.Helper()
	var args map[string]any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		t.Fatal(err)
	}
	return args
}

// TestValidateAcceptsTheVerdictShapes pins submit_review validation as kogen-build calls it
// through review.Validate: the accepted set, and the problem text of every shape and
// inner-validation failure, which never discloses submitted contents (item validate-shape;
// copied from kogen-build build/review_test.go reviewShapeCases and
// TestReviewValidateAcceptanceSet).
func TestValidateAcceptsTheVerdictShapes(t *testing.T) {
	t.Parallel()
	const needInFinding = "The cannot_repair reason must be included in a blocking finding: put the same concrete reason in the message of a blocking path/line finding."
	const needBoundary = "Findings alone do not stop native Review. Repair supported defects within the approved Intent using the review tools. If repair cannot proceed, supply the concrete reason in cannot_repair and include it in a blocking path/line finding."
	const need = "submit_review needs verdict (approve or changes) and a findings list; "
	// A missing or mis-typed verdict/findings refusal also shows a minimal valid example call.
	const example = ". A valid example: {\"verdict\":\"approve\",\"findings\":[]}"
	for i, tc := range []struct {
		args     string
		accepted bool
		problem  string
	}{
		{`{"verdict":"approve","findings":[]}`, true, ""},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"PRIVATE_REVIEW_MARKER"}]}`, true, ""},
		{`{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"PRIVATE_REVIEW_MARKER: app.txt is protected"}]}`, true, ""},
		{`{"verdict":"approve","findings":"[]"}`, false, need + "findings must be a JSON array of objects but was a string"},
		{`{"verdict":"approve"}`, true, ""},
		{`{"verdict":"approve","findings":null}`, false, need + "findings must be a JSON array of objects but was null"},
		{`{"verdict":"approve","findings":{"private":"PRIVATE_REVIEW_MARKER"}}`, false, need + "findings must be a JSON array of objects but was an object"},
		{`{"verdict":"approve","findings":true}`, false, need + "findings must be a JSON array of objects but was a boolean"},
		{`{"verdict":"approve","findings":12345}`, false, need + "findings must be a JSON array of objects but was a number"},
		{`{"findings":[]}`, false, need + "verdict must be approve or changes but was missing"},
		{`{"verdict":null,"findings":[]}`, false, need + "verdict must be approve or changes but was null"},
		{`{"verdict":12345,"findings":[]}`, false, need + "verdict must be approve or changes but was a number"},
		{`{"verdict":["PRIVATE_REVIEW_MARKER"],"findings":[]}`, false, need + "verdict must be approve or changes but was an array"},
		{`{"verdict":"PRIVATE_REVIEW_MARKER","findings":[]}`, false, need + "verdict must be approve or changes but was a string with an unsupported value"},
		{`{}`, false, need + "verdict must be approve or changes but was missing; findings must be a JSON array of objects but was missing"},
		{`{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"wrong"}]}`, false, needBoundary},
		{`{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"wrong"}]}`, false, needInFinding},
		{`{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"wrong: APP.TXT is protected"}]}`, true, ""},
		{`{"verdict":"approve","cannot_repair":"app.txt is protected","findings":[]}`, false, "cannot_repair belongs only on a changes verdict"},
		{`{"verdict":"changes","findings":[{"path":"./app.txt","line":1,"severity":"note","message":"m"},{"path":"deleted.txt","line":1,"severity":"note","message":"m"},{"path":"./app.txt","line":1,"severity":"note","message":"m"}]}`, false, "a changes verdict needs at least one blocking finding. Note findings: ./app.txt:1, deleted.txt:1, ./app.txt:1. Raise one of them to severity blocking, or submit an approve verdict"},
		{`{"verdict":"changes","findings":[{"path":123,"line":1,"severity":"note","message":"PRIVATE_REVIEW_MARKER"}]}`, false, "finding 1: path must be a string; each finding needs path (string), line (integer), severity (blocking or note) and message; a changes verdict needs at least one blocking finding. Note findings: finding 1. Raise one of them to severity blocking, or submit an approve verdict"},
		{`{"verdict":"changes","findings":[{"path":"app.txt","line":1.5,"severity":"note","message":"m"}]}`, false, "finding 1: line must be an integer; each finding needs path (string), line (integer), severity (blocking or note) and message; a changes verdict needs at least one blocking finding. Note findings: finding 1. Raise one of them to severity blocking, or submit an approve verdict"},
		{`{"verdict":"changes","findings":[{"path":"  ","line":1,"severity":"note","message":"m"}]}`, false, "finding 1: path is empty; a changes verdict needs at least one blocking finding. Note findings: finding 1. Raise one of them to severity blocking, or submit an approve verdict"},
		{`{"verdict":"changes","findings":[]}`, false, "a changes verdict needs at least one blocking finding. Add a finding with severity blocking, or submit an approve verdict"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"PRIVATE_REVIEW_MARKER"}]}`, false, "an approve verdict cannot have blocking findings: app.txt:1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1.5,"severity":"note","message":"PRIVATE_REVIEW_MARKER"}]}`, false, "finding 1: line must be an integer; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"first"},{"path":"deleted.txt","line":1,"severity":"note","message":"note"},{"path":"./app.txt","line":1,"severity":"blocking","message":"second"},{"path":"app.txt","line":1,"severity":"blocking","message":"first"}]}`, false, "an approve verdict cannot have blocking findings: app.txt:1, ./app.txt:1, app.txt:1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"},
		{`{"verdict": "approve", "findings": [{"path": 123, "line": 1, "severity": "blocking", "message": "wrong"}]}`, false, "finding 1: path must be a string; each finding needs path (string), line (integer), severity (blocking or note) and message; an approve verdict cannot have blocking findings: finding 1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"},
		{`{"verdict": "approve", "findings": [{"path": "app.txt", "line": 1.5, "severity": "blocking", "message": "wrong"}]}`, false, "finding 1: line must be an integer; each finding needs path (string), line (integer), severity (blocking or note) and message; an approve verdict cannot have blocking findings: finding 1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"},
		{`{"verdict":"approve","findings":[null]}`, false, "finding 1 must be a JSON object; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{}]}`, false, "finding 1: path must be a string; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":"12","severity":"bad"}]}`, false, "finding 1: line must be an integer; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":0,"severity":"bad"}]}`, false, "finding 1: severity must be blocking or note; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":0,"severity":"note"}]}`, false, "finding 1: message must be a string; each finding needs path (string), line (integer), severity (blocking or note) and message"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":""}]}`, false, "app.txt:1: message is empty"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"  \t "}]}`, false, "app.txt:1: message is empty"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"  needs a test  "}]}`, true, ""},
		{`{"verdict":"approve","findings":[{"path":"","line":1,"severity":"note","message":"m"}]}`, false, "finding 1: path is empty"},
		{`{"verdict":"approve","findings":[{"path":"  \t ","line":1,"severity":"note","message":"m"}]}`, false, "finding 1: path is empty"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"m"},{"path":"","line":1,"severity":"note","message":"m"}]}`, false, "finding 2: path is empty"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"m"},{"path":" \t","line":1,"severity":"note","message":"m"}]}`, false, "finding 2: path is empty"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":0,"severity":"note","message":"m"}]}`, false, "app.txt: line must be 1 or more"},
		{`{"verdict":"approve","findings":[{"path":"app.txt","line":-3,"severity":"note","message":"m"}]}`, false, "app.txt: line must be 1 or more"},
		{`{"verdict":"approve","findings":[null,{"path":"app.txt","line":1,"severity":"blocking"}]}`, false, "finding 1 must be a JSON object; each finding needs path (string), line (integer), severity (blocking or note) and message; an approve verdict cannot have blocking findings: app.txt:1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"},
		{`{"verdict":"approve","findings":[{"path":"missing.txt","line":1,"severity":"note","message":"m"}]}`, false, "missing.txt is not a file of the repository"},
		{`{"verdict":"approve","findings":[{"path":"deleted.txt","line":1,"severity":"note","message":"m"}]}`, true, ""},
		{`{"verdict":"approve","findings":[{"path":"dir/../app.txt","line":1,"severity":"note","message":"m"}]}`, true, ""},
		{`{"verdict":"approve","findings":[{"path":"./app.txt","line":1,"severity":"note","message":"m"}]}`, true, ""},
		{`{"verdict":"changes","findings":[{"path":"../outside.txt","line":1,"severity":"blocking","message":"m"}]}`, false, "../outside.txt is not a file of the repository"},
		{`{"verdict":"changes","findings":[{"path":"dir/../../outside.txt","line":1,"severity":"blocking","message":"m"}]}`, false, "dir/../../outside.txt is not a file of the repository"},
		{`{"verdict":"changes","findings":[{"path":"$OUTSIDE","line":1,"severity":"blocking","message":"m"}]}`, false, "$OUTSIDE is not a file of the repository"},
		{`{"verdict":"changes","findings":[{"path":"link.txt","line":1,"severity":"blocking","message":"m"}]}`, false, "link.txt is not a file of the repository"},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			// A regular file next to the checkout root, and an untracked link to it inside.
			outside := filepath.Join(filepath.Dir(in.Candidate.Root), "outside.txt")
			writeFile(t, outside, "OUTSIDE-CONTENT-5c1e\n")
			if err := os.Symlink("../outside.txt", filepath.Join(in.Candidate.Root, "link.txt")); err != nil {
				t.Fatal(err)
			}
			args, problem := strings.ReplaceAll(tc.args, "$OUTSIDE", outside), strings.ReplaceAll(tc.problem, "$OUTSIDE", outside)
			if strings.HasPrefix(problem, need) {
				problem += example
			}
			verdict, problems, err := review.Validate(in, h, decodeArgs(t, args), nil)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-shape accepted "+args, verdict != nil, tc.accepted)
			eq(t, "validate-shape problem "+args, strings.Join(problems, "; "), problem)
			if strings.Contains(strings.Join(problems, ""), "PRIVATE_REVIEW_MARKER") || strings.Contains(strings.Join(problems, ""), "OUTSIDE-CONTENT") {
				t.Error("validate-shape: a submitted value was disclosed")
			}
			if verdict != nil && len(verdict.Findings) == 1 {
				// An accepted path is recorded clean.
				want := "app.txt"
				if strings.Contains(args, "deleted.txt") {
					want = "deleted.txt"
				}
				eq(t, "validate-shape recorded path "+args, fmt.Sprint(verdict.Findings[0]["path"]), want)
			}
		})
	}
}

// TestValidateRefusesAVerdictWithUnreadParts pins that the native reviewer's verdict needs every
// pinned part read (item validate-unread; kogen-build build/review_prefill_test.go and
// k_revod_gate_test.go).
func TestValidateRefusesAVerdictWithUnreadParts(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.unread = []string{"part-1", "part-2"}
	verdict, problems, err := review.Validate(in, h, decodeArgs(t, `{"verdict":"approve","findings":[]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if verdict != nil {
		t.Error("validate-unread: an approval with unread parts was accepted")
	}
	deepEq(t, "validate-unread approve", problems, []string{"Read all pinned source evidence before approving: 2 unread part(s); use read_file on part-1, part-2"})
	_, problems, _ = review.Validate(in, h, decodeArgs(t, `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"m"}]}`), nil)
	deepEq(t, "validate-unread changes", problems, []string{"2 pinned part(s) unread; read them before a verdict; incomplete delivery is not a candidate defect; use read_file on part-1, part-2"})
	h.unread = nil
	verdict, problems, _ = review.Validate(in, h, decodeArgs(t, `{"verdict":"approve","findings":[]}`), nil)
	if verdict == nil || problems != nil {
		t.Errorf("validate-unread: an approval with every part read was refused: %v", problems)
	}
	deepEq(t, "validate-unread verdict", *verdict, review.Verdict{Verdict: "approve", Findings: nil})
}

// TestValidateChecksTheRequirementsOfAVerdict pins the validation of submit_review's requirements
// through review.Validate (item validate-requirements): absent or null is as before, a malformed
// array gives the one shape problem without disclosing a submitted value, an approval needs
// evidence, a met entry and a probe that ran, a changes verdict quotes each unmet requirement in
// a blocking finding, and the accepted verdict carries the entries.
func TestValidateChecksTheRequirementsOfAVerdict(t *testing.T) {
	t.Parallel()
	const shape = "requirements must be a JSON array of objects with requirement (a non-empty string), evidence (test, acceptance, check, probe or none), ref (a string, non-empty unless evidence is none) and met (a boolean)"
	row := func(n int, why string) string { return fmt.Sprintf("requirements row %d: %s; %s", n, why, shape) }
	const noEvidence = `requirement "R1" has no evidence: probe it with shell against the candidate before the verdict`
	const notMet = `requirement "R1" is not met: repair it, or submit changes with a blocking finding that quotes it`
	const noProbe = `requirement "R1" cites a probe that did not run in this review: run its command with shell before citing it`
	const unquoted = `requirement "R1" is not met: a changes verdict needs a blocking finding whose message quotes it`
	entry := func(evidence, ref, met string) string {
		return `{"requirement":"R1","evidence":"` + evidence + `","ref":"` + ref + `","met":` + met + `}`
	}
	blocking := func(message string) string {
		return `{"path":"app.txt","line":1,"severity":"blocking","message":"` + message + `; app.txt is protected"}`
	}
	note := `{"path":"app.txt","line":1,"severity":"note","message":"about R1"}`
	const needBlocking = "a changes verdict needs at least one blocking finding. Note findings: app.txt:1. Raise one of them to severity blocking, or submit an approve verdict; "
	approve := func(req string) string { return `{"verdict":"approve","findings":[],"requirements":` + req + `}` }
	changes := func(finding, req string) string {
		return `{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[` + finding + `],"requirements":` + req + `}`
	}
	probeCall := map[string]any{"type": "function_call", "name": "shell", "call_id": "c1", "arguments": `{"command":"sh probe.sh"}`}
	const namesNothing = `requirement "R1" cites probe "sh probe.sh", which names no file or directory of the current tree: a probe is evidence only when it exercises the candidate; run a focused probe of the requirement with shell on the current tree and cite its exact command`
	const notRun = `requirement "R1" cites acceptance "a", which did not run on the current tree (not_run): naming a scenario is not evidence; cite a probe you ran with shell on the current tree that exercises the requirement, or, when nothing can verify it here, submit changes with a blocking finding that quotes the requirement and says its verification could not run`
	for i, tc := range []struct {
		args    string
		input   []any
		problem string // "" accepts
		entries int
	}{
		{`{"verdict":"approve","findings":[],"requirements":null}`, nil, "", 0},
		{approve(`[]`), nil, "", 0},
		{approve(`"R1"`), nil, shape, 0},
		{approve(`{"requirement":"PRIVATE_REVIEW_MARKER"}`), nil, shape, 0},
		{approve(`["PRIVATE_REVIEW_MARKER"]`), nil, row(1, "a row must be a JSON object"), 0},
		{approve(`[{"evidence":"test","ref":"t","met":true}]`), nil, row(1, "requirement must be a non-empty string"), 0},
		{approve(`[{"requirement":"","evidence":"test","ref":"t","met":true}]`), nil, row(1, "requirement must be a non-empty string"), 0},
		{approve(`[{"requirement":" \t\n","evidence":"test","ref":"t","met":true}]`), nil, row(1, "requirement must be a non-empty string"), 0},
		{approve(`[{"requirement":"  Totals are rounded  ","evidence":"test","ref":"t","met":true}]`), nil, "", 1},
		{approve(`[{"requirement":"PRIVATE_REVIEW_MARKER","evidence":"maybe","ref":"t","met":true}]`), nil, row(1, "evidence must be test, acceptance, check, probe or none"), 0},
		{approve(`[{"requirement":"PRIVATE_REVIEW_MARKER","evidence":"test","ref":"","met":true}]`), nil, row(1, "a ref is required unless evidence is none"), 0},
		{approve(`[` + entry("test", "   ", "true") + `]`), nil, row(1, "a ref is required unless evidence is none"), 0},
		{approve(`[` + entry("acceptance", `\t`, "true") + `]`), nil, row(1, "a ref is required unless evidence is none"), 0},
		{approve(`[` + entry("check", "   ", "true") + `]`), nil, row(1, "a ref is required unless evidence is none"), 0},
		{approve(`[` + entry("probe", `\n`, "true") + `]`), nil, row(1, "a ref is required unless evidence is none"), 0},
		{approve(`[` + entry("test", "  t  ", "true") + `]`), nil, "", 1},
		{approve(`[{"requirement":"R1","evidence":"test","ref":42,"met":true}]`), nil, row(1, "ref must be a string, and a ref is required unless evidence is none"), 0},
		{approve(`[{"requirement":"PRIVATE_REVIEW_MARKER","evidence":"test","ref":"t","met":"true"}]`), nil, row(1, "met must be a boolean"), 0},
		{approve(`[` + entry("test", "t", "true") + `,{"requirement":"PRIVATE_REVIEW_MARKER"}]`), nil, row(2, "evidence must be test, acceptance, check, probe or none"), 0},
		{approve(`[` + entry("none", "", "false") + `]`), nil, notMet, 0},
		{approve(`[` + entry("test", "t", "false") + `]`), nil, notMet, 0},
		{approve(`[` + entry("probe", "sh probe.sh", "true") + `]`), nil, noProbe, 0},
		{approve(`[` + entry("probe", "sh probe.sh", "true") + `]`), []any{probeCall}, namesNothing, 0},
		{approve(`[` + entry("acceptance", "a", "true") + `]`), nil, notRun, 0},
		{approve(`[` + entry("test", "t", "true") + `]`), nil, "", 1},
		{changes(blocking("R1 is missing"), `[`+entry("none", "", "false")+`]`), nil, `requirement "R1" has no evidence, and that is the only ground of this changes verdict: no focused check of the candidate has run in this review and no tool or environment limitation is recorded. A missing check is unverified, not a defect of the candidate. Run one focused check of this requirement with shell on the current tree and cite its exact command, or, when it cannot safely run here, submit changes with cannot_repair and a blocking finding that states the concrete reason it cannot run`, 0},
		{changes(blocking("R1 is missing"), `[`+entry("probe", "sh probe.sh", "false")+`]`), nil, "", 1},
		{changes(blocking("it is missing"), `[`+entry("probe", "sh probe.sh", "false")+`]`), nil, unquoted, 0},
		{changes(note, `[`+entry("probe", "sh probe.sh", "false")+`]`), nil, needBlocking + unquoted, 0},
		{changes(blocking("it is missing"), `[`+entry("none", "", "true")+`]`), nil, "", 1},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			verdict, problems, err := review.Validate(in, h, decodeArgs(t, tc.args), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-requirements accepted "+tc.args, verdict != nil, tc.problem == "")
			eq(t, "validate-requirements problem "+tc.args, strings.Join(problems, "; "), tc.problem)
			if strings.Contains(strings.Join(problems, ""), "PRIVATE_REVIEW_MARKER") {
				t.Error("validate-requirements: a submitted value was disclosed")
			}
			if verdict != nil {
				eq(t, "validate-requirements entries "+tc.args, len(verdict.Requirements), tc.entries)
			}
		})
	}
	in, h := newReview(t)
	verdict, _, err := review.Validate(in, h, decodeArgs(t, approve(`[`+entry("test", "t", "true")+`]`)), nil)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "validate-requirements verdict", *verdict, review.Verdict{Verdict: "approve", Requirements: []review.Requirement{{Requirement: "R1", Evidence: "test", Ref: "t", Met: true}}})
}

// TestValidateJudgesRequirementEvidenceOnTheCurrentTree pins each outcome of the evidence check
// of an approval's acceptance and probe entries through review.Validate (item validate-evidence):
// an acceptance scenario establishes a requirement only when the pass under review is of the
// current tree and the scenarios the reference cites passed, and a probe only when it names a
// file or directory of the candidate and its latest run in the input succeeded; a later approval
// cannot drop a requirement an earlier submission listed; test and changes entries are as before.
func TestValidateJudgesRequirementEvidenceOnTheCurrentTree(t *testing.T) {
	t.Parallel()
	const suffix = "cite a probe you ran with shell on the current tree that exercises the requirement, or, when nothing can verify it here, submit changes with a blocking finding that quotes the requirement and says its verification could not run"
	scenario := func(name, status string) verify.ScenarioResult {
		return verify.ScenarioResult{Name: name, Status: status, Steps: []verify.StepRecord{{Keyword: "Given ", Text: "step of " + name}}}
	}
	acceptance := func(scenarios ...verify.ScenarioResult) *verify.Acceptance {
		return &verify.Acceptance{Scenarios: scenarios}
	}
	template := func(name, status string) verify.ScenarioResult {
		sc, title := scenario(name, status), "Add <n>"
		sc.OutlineName = &title
		return sc
	}
	approve := func(evidence, ref string) string {
		return `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"` + evidence + `","ref":"` + ref + `","met":true}]}`
	}
	call := func(id, command string) []any {
		return []any{map[string]any{"type": "function_call", "name": "shell", "call_id": id, "arguments": `{"command":"` + command + `"}`}}
	}
	withOutput := func(id, command, output string) []any {
		return append(call(id, command), map[string]any{"type": "function_call_output", "call_id": id, "output": output})
	}
	// Locked copy declarations of the approved Intent and the exact rendered observation of R1.
	const declR1 = `{"requirement":"R1","surface":"app dialog","copy":"Save","role":"button","name":"Save"}`
	const declR2 = `{"requirement":"R2","surface":"list row","copy":"Delete","role":"button","name":"Delete"}`
	const renderedR1 = `{"surface":"app dialog","copy":"Save","role":"button","name":"Save"}`
	lockIntent := func(decls ...string) string {
		return "# Fixture intent\n\n```kogen-locked-copy\n[" + strings.Join(decls, ",") + "]\n```\n"
	}
	for _, tc := range []struct {
		name       string
		acceptance *verify.Acceptance
		tree       string // "": the current tree, "other": another
		intent     string // "": the fixture Intent, without a locked copy declaration
		args       string
		input      []any
		problems   []string // nil accepts
	}{
		{"not run", nil, "", "", approve("acceptance", "S"), nil, []string{`requirement "R1" cites acceptance "S", which did not run on the current tree (not_run): naming a scenario is not evidence; ` + suffix}},
		{"another tree", acceptance(scenario("S", "passed")), "other", "", approve("acceptance", "S"), nil, []string{`requirement "R1" cites acceptance "S", whose result is of tree $PASS, not of the current tree $CURRENT: an earlier result is history and does not establish the requirement on the current tree; ` + suffix}},
		{"no scenario cited", acceptance(scenario("S", "passed")), "", "", approve("acceptance", "other"), nil, []string{`requirement "R1" cites acceptance "other", which names no scenario of the acceptance result: name the scenario that exercises the requirement, or ` + suffix}},
		{"cited by step text", acceptance(scenario("S", "passed")), "", "", approve("acceptance", "step of S"), nil, nil},
		{"failed", acceptance(scenario("S", "passed"), scenario("T", "failed")), "", "", approve("acceptance", "S and T"), nil, []string{`requirement "R1" cites acceptance scenario "T", which failed on the current tree: the observed result contradicts met; repair the candidate, or submit changes with a blocking finding that quotes the requirement`}},
		{"skipped", acceptance(scenario("S", "skipped")), "", "", approve("acceptance", "S"), nil, []string{`requirement "R1" cites acceptance scenario "S", whose result on the current tree is skipped, not passed: ` + suffix}},
		{"passed", acceptance(scenario("S", "passed")), "", "", approve("acceptance", "S"), nil, nil},
		{"template title with all rows passed", acceptance(template("Add 1", "passed"), template("Add 2", "passed")), "", "", approve("acceptance", "Add <n>"), nil, nil},
		{"template title with a failed row", acceptance(template("Add 1", "passed"), template("Add 2", "failed")), "", "", approve("acceptance", "Add <n>"), nil, []string{`requirement "R1" cites acceptance scenario "Add 2", which failed on the current tree: the observed result contradicts met; repair the candidate, or submit changes with a blocking finding that quotes the requirement`}},
		{"one row of a template", acceptance(template("Add 1", "passed"), template("Add 2", "failed")), "", "", approve("acceptance", "Add 1"), nil, nil},
		{"probe naming nothing", nil, "", "", approve("probe", "echo ok"), withOutput("c1", "echo ok", "exit status: 0\nok"), []string{`requirement "R1" cites probe "echo ok", which names no file or directory of the current tree: a probe is evidence only when it exercises the candidate; run a focused probe of the requirement with shell on the current tree and cite its exact command`}},
		{"probe that failed", nil, "", "", approve("probe", "cat app.txt"), withOutput("c1", "cat app.txt", "exit status: 1\n"), []string{`requirement "R1" cites probe "cat app.txt", whose latest run in this review did not succeed (exit status 1): a probe that did not succeed does not show the requirement met; repair the candidate, or submit changes with a blocking finding that quotes the requirement`}},
		{"probe without output", nil, "", "", approve("probe", "cat app.txt"), call("c1", "cat app.txt"), []string{`requirement "R1" cites probe "cat app.txt", whose latest run in this review did not succeed (no exit status): a probe that did not succeed does not show the requirement met; repair the candidate, or submit changes with a blocking finding that quotes the requirement`}},
		{"probe that succeeded", nil, "", "", approve("probe", "cat app.txt"), withOutput("c1", "cat app.txt", "exit status: 0\ncandidate\n"), nil},
		{"probe naming a directory", nil, "", "", approve("probe", "ls ./.kogen/..."), withOutput("c1", "ls ./.kogen/...", "exit status: 0\n"), nil},
		{"the latest run counts", nil, "", "", approve("probe", "cat app.txt"), append(withOutput("c1", "cat app.txt", "exit status: 1\n"), withOutput("c2", "cat app.txt", "exit status: 0\n")...), nil},
		{"test entry", nil, "", "", approve("test", "TestX"), nil, nil},
		{"locked copy row omitted", nil, "", lockIntent(declR1, declR2), `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true,"rendered":` + renderedR1 + `}]}`, nil, []string{lockedMissing("R2", "list row")}},
		{"locked copy rendered on probe", nil, "", lockIntent(declR1), `{"verdict":"approve","findings":[],"requirements":[{"requirement":" r1 ","evidence":"probe","ref":"cat app.txt","met":true,"rendered":` + renderedR1 + `}]}`, withOutput("c1", "cat app.txt", "exit status: 0\ncandidate\n"), nil},
		{"locked copy probe without rendered", nil, "", lockIntent(declR1), approve("probe", "cat app.txt"), withOutput("c1", "cat app.txt", "exit status: 0\ncandidate\n"), []string{lockedRendered("R1")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			in.Evidence.Pass.Acceptance = tc.acceptance
			if tc.tree != "" {
				in.Evidence.Pass.Tree = otherTree
			}
			if tc.intent != "" {
				in.Intent.Text = tc.intent
			}
			verdict, problems, err := review.Validate(in, h, decodeArgs(t, tc.args), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-evidence accepted", verdict != nil, tc.problems == nil)
			for i, want := range tc.problems {
				tc.problems[i] = strings.NewReplacer("$PASS", otherTree, "$CURRENT", greenTree).Replace(want)
			}
			deepEq(t, "validate-evidence problems", problems, tc.problems)
		})
	}

	// An unmet entry of a changes verdict is not judged against the evidence.
	in, h := newReview(t)
	verdict, problems, err := review.Validate(in, h, decodeArgs(t, `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 could not be verified: required service is unavailable"}],"cannot_repair":"required service is unavailable","requirements":[{"requirement":"R1","evidence":"acceptance","ref":"S","met":false}]}`), nil)
	if err != nil || verdict == nil || problems != nil {
		t.Errorf("validate-evidence: a changes verdict was judged against the evidence: %v %v", problems, err)
	}

	// The extension is ignored on ordinary rows, including alongside a locked row.
	in, h = newReview(t)
	in.Intent.Text = lockIntent(declR1)
	verdict, problems, err = review.Validate(in, h, decodeArgs(t, `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true,"rendered":`+renderedR1+`},{"requirement":"ordinary","evidence":"test","ref":"t","met":true,"rendered":{"copy":"irrelevant"}}]}`), nil)
	if err != nil || verdict == nil || problems != nil || verdict.Requirements[1].Rendered != nil {
		t.Fatalf("ordinary rendered extension must be ignored: %v %v %v", verdict, problems, err)
	}

	// The accepted locked row retains its rendered observation with its citation.
	in, h = newReview(t)
	in.Intent.Text = lockIntent(declR1)
	verdict, problems, err = review.Validate(in, h, decodeArgs(t, `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"cat app.txt","met":true,"rendered":`+renderedR1+`}]}`), withOutput("c1", "cat app.txt", "exit status: 0\ncandidate\n"))
	if err != nil || verdict == nil || problems != nil {
		t.Fatalf("validate-evidence locked retention: not accepted: %v %v", problems, err)
	}
	deepEq(t, "validate-evidence locked retained rendered", verdict.Requirements[0].Rendered, map[string]any{"surface": "app dialog", "copy": "Save", "role": "button", "name": "Save"})
}

// TestValidateJudgesCheckEvidence pins check-evidence validation through review.Validate:
// a passed check on the current tree is accepted, while empty checks, a stale native tree,
// a blank or unknown ref (listing the pass check names), a nonzero Status, or Failing (either
// the check name or "check:<name>") are refused.
func TestValidateJudgesCheckEvidence(t *testing.T) {
	t.Parallel()
	approve := func(ref string) string {
		return `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"check","ref":"` + ref + `","met":true}]}`
	}
	for _, tc := range []struct {
		name      string
		configure func(*review.Input)
		ref       string
		accepted  bool
		want      []string
	}{
		{
			name:     "passed",
			ref:      "go-test",
			accepted: true,
		},
		{
			name: "empty checks",
			configure: func(in *review.Input) {
				in.Evidence.Pass.Checks = nil
			},
			ref:  "go-test",
			want: []string{"no configured check results"},
		},
		{
			name: "stale native tree",
			configure: func(in *review.Input) {
				in.Evidence.Pass.Tree = otherTree
			},
			ref:  "go-test",
			want: []string{"whose result is of tree", otherTree, greenTree},
		},
		{
			name: "blank ref",
			ref:  "   ",
			want: []string{"a ref is required unless evidence is none"},
		},
		{
			name: "unknown ref lists pass checks",
			ref:  "no-such-check",
			want: []string{"vet", "go-test"},
		},
		{
			name: "nonzero status",
			configure: func(in *review.Input) {
				in.Evidence.Pass.Checks[1].Status = 1
			},
			ref:  "go-test",
			want: []string{"failed on the current tree", "exit status 1"},
		},
		{
			name: "failing by check prefix",
			configure: func(in *review.Input) {
				in.Evidence.Pass.Failing = []string{"check:go-test"}
			},
			ref:  "go-test",
			want: []string{"failed on the current tree"},
		},
		{
			name: "failing by check name",
			configure: func(in *review.Input) {
				in.Evidence.Pass.Failing = []string{"go-test"}
			},
			ref:  "go-test",
			want: []string{"failed on the current tree"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			in.Evidence.Pass.Checks = []verify.CommandResult{
				{Name: "vet", Command: "go vet ./...", Status: 0},
				{Name: "go-test", Command: "go test ./...", Status: 0},
			}
			in.Evidence.Pass.Green = true
			if tc.configure != nil {
				tc.configure(&in)
			}
			verdict, problems, err := review.Validate(in, h, decodeArgs(t, approve(tc.ref)), nil)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-check accepted", verdict != nil, tc.accepted)
			if tc.accepted {
				eq(t, "validate-check problems", len(problems), 0)
				return
			}
			joined := strings.Join(problems, "; ")
			for _, sub := range tc.want {
				if !strings.Contains(joined, sub) {
					t.Errorf("validate-check %s: got %q, want substring %q", tc.name, joined, sub)
				}
			}
		})
	}
}

// lockedMissing is the problem of a locked copy obligation with no requirements row.
func lockedMissing(req, surface string) string {
	return `requirement "` + req + `" is a locked copy obligation of the approved Intent and has no requirements row: add a row for it with eligible evidence, recording in rendered the surface, visible copy, accessible role and accessible name observed at "` + surface + `"`
}

// lockedRendered is the problem of a locked copy row that records no rendered observation: it
// names all four facts as missing, and no approved value.
func lockedRendered(req string) string {
	return `requirement "` + req + `" is a locked copy obligation of the approved Intent: its requirements row records rendered facts that do not match the declaration: surface is missing, copy is missing, role is missing, name is missing; observe the candidate at that surface and record what the cited evidence shows, not the approved expectations`
}

// Recorded references use retained observations, not tokens found in conversation text.
func TestValidateResolvesRecordedProbeReferences(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	zero, seven := 0, 7
	ok := review.ProbeRun{Ref: "probe-1", Command: "cat app.txt", Status: &zero, Tree: greenTree}
	bad := review.ProbeRun{Ref: "probe-2", Command: ok.Command, Status: &seven, Tree: greenTree}
	missingStatus, missingTree, stale, refused, unrelated := ok, ok, ok, ok, ok
	missingStatus.Status, missingTree.Tree, stale.Tree = nil, "", otherTree
	refused.Refused, unrelated.Command = []string{"fixture operation refused"}, "echo unrelated"
	collision := review.ProbeRun{Ref: "probe-2", Command: "probe-1", Status: &seven, Tree: greenTree}
	badFirst, okSecond := bad, ok
	badFirst.Ref, okSecond.Ref = ok.Ref, bad.Ref
	const unknown = "did not run in this review"
	for _, tc := range []struct {
		name, ref string
		runs      []review.ProbeRun
		problems  []string // nil accepts; otherwise all fragments must be in the reason
	}{
		{"retained", "probe-1", []review.ProbeRun{ok}, nil},
		{"unknown", "probe-99", []review.ProbeRun{ok}, []string{unknown}},
		{"output is not a record", "probe-1", nil, []string{unknown}},
		{"not a whole token", "probe-1\n", []review.ProbeRun{ok}, []string{unknown}},
		{"prose is not a token", "passed via probe-1", []review.ProbeRun{ok}, []string{unknown}},
		{"partial command", "cat app", []review.ProbeRun{ok}, []string{unknown}},
		{"missing status", "probe-1", []review.ProbeRun{missingStatus}, []string{"no exit status"}},
		{"missing tree", "probe-1", []review.ProbeRun{missingTree}, []string{"no recorded tree"}},
		{"stale", "probe-1", []review.ProbeRun{stale}, []string{otherTree, greenTree}},
		{"restriction", "probe-1", []review.ProbeRun{refused}, []string{"unrun-by-environment", "fixture operation refused"}},
		{"irrelevant", "probe-1", []review.ProbeRun{unrelated}, []string{"names no file or directory"}},
		{"superseded success", "probe-1", []review.ProbeRun{ok, bad}, []string{"not the latest run"}},
		{"exact command checks latest failure", ok.Command, []review.ProbeRun{ok, bad}, []string{"exit status 7"}},
		{"earlier failure retains its status", "probe-1", []review.ProbeRun{badFirst, okSecond}, []string{"exit status 7"}},
		{"latest reference succeeds", "probe-2", []review.ProbeRun{badFirst, okSecond}, nil},
		{"exact command wins a collision", "probe-1", []review.ProbeRun{ok, collision}, []string{"names no file or directory"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := (review.Session{ProbeRuns: tc.runs}).Encode()
			if err != nil {
				t.Fatal(err)
			}
			in.Checkpoint = &review.Checkpoint{Session: raw}
			args := decodeArgs(t, fmt.Sprintf(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":%q,"met":true}]}`, tc.ref))
			input := []any{map[string]any{"type": "function_call_output", "call_id": "fake", "output": "exit status: 0\nprobe ref: probe-1\n\n"}}
			v, problems, err := review.Validate(in, h, args, input)
			if err != nil {
				t.Fatal(err)
			}
			if tc.problems == nil {
				if v == nil || len(problems) != 0 {
					t.Fatalf("recorded evidence was not accepted: %v", problems)
				}
				eq(t, "submitted reference", v.Requirements[0].Ref, tc.ref)
				return
			}
			if v != nil || len(problems) != 1 {
				t.Fatalf("want one refusal, got verdict %v and problems %v", v, problems)
			}
			for _, reason := range tc.problems {
				if !strings.Contains(problems[0], reason) {
					t.Errorf("refusal %q does not explain %q", problems[0], reason)
				}
			}
		})
	}
}

// TestValidateIdentifiesRequirementsByNormalizedText pins the identity of a requirement through
// review.Validate (item validate-requirements): its text without leading and trailing whitespace,
// each run of whitespace as one space, letter case ignored. Entries of one identity are merged
// into one stored requirement with the first spelling: met false wins and the stored evidence and
// ref are those of an unmet entry, so a conflicting duplicate never approves an unmet requirement;
// requirements that differ in words stay separate; a changes verdict's blocking finding quotes a
// requirement under the same identity.
func TestValidateIdentifiesRequirementsByNormalizedText(t *testing.T) {
	t.Parallel()
	const notMet = `requirement "R1" is not met: repair it, or submit changes with a blocking finding that quotes it`
	const unquoted = `requirement "R1" is not met: a changes verdict needs a blocking finding whose message quotes it`
	entry := func(text, evidence, ref, met string) string {
		return `{"requirement":"` + text + `","evidence":"` + evidence + `","ref":"` + ref + `","met":` + met + `}`
	}
	blocking := func(message string) string {
		return `{"path":"app.txt","line":1,"severity":"blocking","message":"` + message + `; app.txt is protected"}`
	}
	approve := func(reqs ...string) string {
		return `{"verdict":"approve","findings":[],"requirements":[` + strings.Join(reqs, ",") + `]}`
	}
	changes := func(message string, reqs ...string) string {
		return `{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[` + blocking(message) + `],"requirements":[` + strings.Join(reqs, ",") + `]}`
	}
	for _, tc := range []struct {
		name    string
		args    string
		problem string // "" accepts
		texts   []string
	}{
		{"respelled entries agree", approve(entry("R1", "test", "t", "true"), entry(" r1 ", "test", "t", "true")), "", []string{"R1"}},
		{"whitespace runs agree", approve(entry("a  b", "test", "t", "true"), entry("A\\tB", "test", "t", "true")), "", []string{"a  b"}},
		{"differ in met, approve", approve(entry("R1", "test", "t", "true"), entry(" r1 ", "test", "t", "false")), notMet, nil},
		{"unmet without evidence, approve", approve(entry("R1", "test", "t", "true"), entry("r1", "none", "", "false")), notMet, nil},
		{"differ in evidence, approve", approve(entry("R1", "test", "t", "true"), entry("r1", "acceptance", "t", "true")), "", []string{"R1"}},
		{"differ in ref, approve", approve(entry("R1", "test", "t", "true"), entry("r1", "test", "u", "true")), "", []string{"R1"}},
		{"ref compares exactly", approve(entry("R1", "test", "T", "true"), entry("r1", "test", "t", "true")), "", []string{"R1"}},
		{"differ in met, changes", changes("R1 fails", entry("R1", "test", "t", "true"), entry("r1", "test", "t", "false")), "", []string{"R1"}},
		{"differ in ref, changes", changes("R1 fails", entry("R1", "test", "t", "false"), entry("r1", "test", "u", "false")), "", []string{"R1"}},
		{"differ in evidence, changes", changes("R1 fails", entry("R1", "test", "t", "false"), entry("r1", "none", "", "false")), "", []string{"R1"}},
		{"differ in words", approve(entry("prints a total", "test", "t", "true"), entry("prints a total in bytes", "test", "t", "true")), "", []string{"prints a total", "prints a total in bytes"}},
		{"quote under identity", changes("so  r1 FAILS here", entry("R1", "test", "t", "false")), "", []string{"R1"}},
		{"quote differs in words", changes("it fails", entry("R1", "test", "t", "false")), unquoted, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			verdict, problems, err := review.Validate(in, h, decodeArgs(t, tc.args), nil)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-requirements identity problem "+tc.name, strings.Join(problems, "; "), tc.problem)
			if tc.problem != "" {
				return
			}
			var texts []string
			for _, q := range verdict.Requirements {
				texts = append(texts, q.Requirement)
			}
			deepEq(t, "validate-requirements identity entries "+tc.name, texts, tc.texts)
		})
	}

	// A conflicting duplicate merges to one unmet requirement carrying the unmet entry's evidence
	// and ref: met false wins even when the met entry is listed first, so merging never approves it.
	in, h := newReview(t)
	verdict, problems, err := review.Validate(in, h, decodeArgs(t, changes("R1 fails", entry("R1", "acceptance", "a", "true"), entry("r1", "probe", "p", "false"))), nil)
	if err != nil || verdict == nil || problems != nil {
		t.Fatalf("validate-requirements merge: not accepted: %v %v", problems, err)
	}
	deepEq(t, "validate-requirements merge met-false-wins", verdict.Requirements, []review.Requirement{{Requirement: "R1", Evidence: "probe", Ref: "p", Met: false}})
}

// TestValidateCollapsesDuplicateFindings pins that identical findings (same clean path, line,
// severity and message after trimming) are kept once in first-submitted order with the first
// copy's fields, that at most 50 findings of each severity are kept in submitted order with the
// dropped counts recorded as Verdict.Dropped (absent when nothing was dropped), and that a
// collapse never leaves a changes verdict without its blocking finding (item validate-findings).
func TestValidateCollapsesDuplicateFindings(t *testing.T) {
	t.Parallel()
	finding := func(path string, line int, severity, message string) string {
		if severity == "blocking" {
			trimmed := strings.TrimRightFunc(message, unicode.IsSpace)
			message = trimmed + "; app.txt is protected" + message[len(trimmed):]
		}
		b, _ := json.Marshal(map[string]any{"path": path, "line": line, "severity": severity, "message": message})
		return string(b)
	}
	many := func(severity string, n int) string {
		var items []string
		for i := 1; i <= n; i++ {
			items = append(items, finding("app.txt", i, severity, fmt.Sprintf("finding %d", i)))
		}
		return strings.Join(items, ",")
	}
	for _, tc := range []struct {
		name     string
		verdict  string
		findings string
		lines    []int
		messages []string
		dropped  *review.Dropped
	}{
		{"copies", "changes", strings.Join([]string{
			finding("app.txt", 1, "blocking", "m"), finding("./app.txt", 1, "blocking", "m"),
			finding("dir/../app.txt", 1, "blocking", " \tm \n"), finding("app.txt", 1, "blocking", "m")}, ","),
			[]int{1}, []string{"m"}, nil},
		{"order", "changes", strings.Join([]string{
			finding("app.txt", 2, "blocking", "b"), finding("app.txt", 1, "blocking", "a"),
			finding("app.txt", 2, "blocking", "b"), finding("app.txt", 3, "note", "n"), finding("app.txt", 1, "blocking", " a")}, ","),
			[]int{2, 1, 3}, []string{"b", "a", "n"}, nil},
		{"line and severity differ", "changes", strings.Join([]string{
			finding("app.txt", 1, "blocking", "m"), finding("app.txt", 2, "blocking", "m"), finding("app.txt", 1, "note", "m")}, ","),
			[]int{1, 2, 1}, []string{"m", "m", "m"}, nil},
		{"approve notes", "approve", finding("app.txt", 1, "note", "n") + "," + finding("app.txt", 1, "note", "n"), []int{1}, []string{"n"}, nil},
		{"50 blocking", "changes", many("blocking", 50), nil, nil, nil},
		{"51 notes", "approve", many("note", 51), nil, nil, &review.Dropped{Note: 1}},
		{"60 blocking", "changes", many("blocking", 60), nil, nil, &review.Dropped{Blocking: 10}},
		{"duplicates are not dropped", "changes", many("blocking", 50) + "," + many("blocking", 50), nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), strings.Repeat("candidate\n", 60))
			args := decodeArgs(t, `{"verdict":"`+tc.verdict+`","findings":[`+tc.findings+`]}`)
			if tc.verdict == "changes" {
				args["cannot_repair"] = "app.txt is protected"
			}
			verdict, problems, err := review.Validate(in, h, args, nil)
			if err != nil || verdict == nil {
				t.Fatalf("validate-findings %s: not accepted: %v %v", tc.name, problems, err)
			}
			deepEq(t, "validate-findings dropped "+tc.name, verdict.Dropped, tc.dropped)
			b, err := json.Marshal(verdict)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "validate-findings dropped key "+tc.name, strings.Contains(string(b), `"dropped"`), tc.dropped != nil)
			if tc.dropped != nil {
				want := fmt.Sprintf(`"dropped":{"blocking":%d,"note":%d}`, tc.dropped.Blocking, tc.dropped.Note)
				eq(t, "validate-findings dropped json "+tc.name, strings.Contains(string(b), want), true)
			}
			if tc.lines == nil {
				// 50 kept, the first fifty submitted, in order.
				eq(t, "validate-findings count "+tc.name, len(verdict.Findings), 50)
				for i, f := range verdict.Findings {
					eq(t, "validate-findings message "+tc.name, strings.TrimSuffix(fmt.Sprint(f["message"]), "; app.txt is protected"), fmt.Sprintf("finding %d", i+1))
				}
				return
			}
			eq(t, "validate-findings count "+tc.name, len(verdict.Findings), len(tc.lines))
			for i, f := range verdict.Findings {
				eq(t, "validate-findings line "+tc.name, fmt.Sprint(f["line"]), fmt.Sprint(tc.lines[i]))
				eq(t, "validate-findings message "+tc.name, strings.TrimSuffix(strings.TrimSpace(fmt.Sprint(f["message"])), "; app.txt is protected"), tc.messages[i])
				eq(t, "validate-findings path "+tc.name, fmt.Sprint(f["path"]), "app.txt")
			}
		})
	}
	// The first copy is kept as submitted: its message is not trimmed.
	in, h := newReview(t)
	verdict, _, err := review.Validate(in, h, decodeArgs(t, `{"verdict":"changes","cannot_repair":"app.txt is protected","findings":[`+finding("app.txt", 1, "blocking", " m ")+`,`+finding("app.txt", 1, "blocking", "m")+`]}`), nil)
	if err != nil || verdict == nil {
		t.Fatal("validate-findings first copy: not accepted")
	}
	eq(t, "validate-findings first copy message", fmt.Sprint(verdict.Findings[0]["message"]), " m; app.txt is protected ")
}

// TestValidateRefusalNamesTheOneChangedFileItMatches pins the hint of a refused finding path
// through review.Validate and the external review: exactly one changed path matching by
// whole-component suffix in either direction gives "; did you mean MATCH"; none, several, an
// escaping or an existing path give the text as before.
func TestValidateRefusalNamesTheOneChangedFileItMatches(t *testing.T) {
	t.Parallel()
	const refused = " is not a file of the repository"
	for _, tc := range []struct {
		name    string
		changed []string
		path    string
		want    string
	}{
		{"doubled prefix", []string{"lib/studio_web.ex"}, "lib/studio_web/lib/studio_web.ex", "lib/studio_web/lib/studio_web.ex" + refused + "; did you mean lib/studio_web.ex"},
		{"cited is a suffix", []string{"app/a/config.ex"}, "config.ex", "config.ex" + refused + "; did you mean app/a/config.ex"},
		{"cleaned first", []string{"lib/studio_web.ex"}, "x/../lib/studio_web.ex/./lib/studio_web.ex", "x/../lib/studio_web.ex/./lib/studio_web.ex" + refused + "; did you mean lib/studio_web.ex"},
		{"no match", []string{"lib/studio_web.ex"}, "missing.txt", "missing.txt" + refused},
		{"whole components only", []string{"web.ex"}, "studio_web.ex", "studio_web.ex" + refused},
		{"two matches", []string{"app/a/config.ex", "app/b/config.ex"}, "config.ex", "config.ex" + refused},
		{"leaves the root", []string{"outside.txt"}, "../outside.txt", "../outside.txt" + refused},
		{"leaves the root inside", []string{"outside.txt"}, "dir/../../outside.txt", "dir/../../outside.txt" + refused},
		{"absolute", []string{"outside.txt"}, "/outside.txt", "/outside.txt" + refused},
		{"link", []string{"dir/link.txt"}, "link.txt", "link.txt" + refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			outside := filepath.Join(filepath.Dir(in.Candidate.Root), "outside.txt")
			writeFile(t, outside, "OUTSIDE-CONTENT-5c1e\n")
			if err := os.Symlink("../outside.txt", filepath.Join(in.Candidate.Root, "link.txt")); err != nil {
				t.Fatal(err)
			}
			for _, f := range tc.changed {
				full := filepath.Join(in.Candidate.Root, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				writeFile(t, full, "changed\n")
			}
			tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
			if err != nil {
				t.Fatal(err)
			}
			in.Candidate.Tree = tree
			in.Evidence.Pass.Tree = tree
			finding := map[string]any{"path": tc.path, "line": 1, "severity": "blocking", "message": "m"}
			args := map[string]any{"verdict": "changes", "findings": []any{finding}}
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			_, problems, err := review.Validate(in, h, decodeArgs(t, string(raw)), nil)
			if err != nil {
				t.Fatal(err)
			}
			deepEq(t, "validate-hint native "+tc.name, problems, []string{tc.want})
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(string(raw)), structured(string(raw)), structured(string(raw))}}
			_, _ = review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
			if len(x.inputs) < 2 || !strings.Contains(x.inputs[1].Feedback, tc.want+". A valid example: ") {
				t.Errorf("validate-hint external %s: feedback does not carry the same problem %q", tc.name, tc.want)
			}
		})
	}
}
