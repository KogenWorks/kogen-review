package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// TestExternalReviewApprovesInItsOwnSession pins the review kogen-build runs for an external
// review role (review.NewExternal(ex, desc, max) through its delegate): one fresh executor
// session of the review role with the structured submit_review schema and the round cap, the
// material retained privately before anything is sent (review-<n>-material.json and its
// authority and source files, 0600 in a 0700 folder), its delivery in the completed round, the
// review executor state, and the approval of the pass (items external-approve, material-json;
// kogen-build build/review_lineup_test.go and executor_external.go).
func TestExternalReviewApprovesInItsOwnSession(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	round := structured(`{"verdict":"approve","findings":[]}`)
	round.Usage = executor.Usage{Input: core.Count(1500), Cached: core.Count(500), Output: core.Count(150), State: executor.UsageComplete}
	x := &fakeExecutor{t: t, results: []executor.RoundResult{round}}
	// The Build's executor state already holds earlier usage: the account counts only this round.
	in.Executor = &core.ExecutorState{Name: "fixture-executor", SessionID: "earlier", Rounds: 3,
		Usage: core.ExecutorUsage{Input: core.Count(7000), Cached: core.Count(2000), Output: core.Count(700), Reasoning: core.Count(0), State: executor.UsageComplete}}
	r := review.NewExternal(x, externalDescriptor(), 4)
	ap, err := r.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	if ap.Account == nil {
		t.Fatal("review-account: the external approval has no Account")
	}
	eq(t, "review-account requests", ap.Account.Review.Requests, 1)
	deepEq(t, "review-account tokens", []*int{ap.Account.Review.Input, ap.Account.Review.Cached, ap.Account.Review.Output}, []*int{core.Count(1500), core.Count(500), core.Count(150)})
	eq(t, "review-account repair rounds", ap.Account.RepairRounds, 0)
	eq(t, "review-account first tree green", ap.Account.Effect.FirstTreeGreen, true)
	eq(t, "external-approve verdict", ap.Record.Verdict, "approve")
	eq(t, "external-approve pass", ap.Pass.Tree, greenTree)
	eq(t, "external-approve sessions", x.starts, 1)
	task := x.tasks[0]
	eq(t, "external-approve role", task.Role, executor.RoleReview)
	eq(t, "external-approve model", task.Model, reviewRole.Model)
	eq(t, "external-approve effort", task.Effort, reviewRole.Effort)
	eq(t, "external-approve max rounds", task.MaxRounds, 4)
	eq(t, "external-approve run id", task.RunID, in.Run.ID)
	var schema map[string]any
	if err := json.Unmarshal(task.Schema, &schema); err != nil || schema["type"] != "object" {
		t.Errorf("external-approve schema: %s", task.Schema)
	}
	eq(t, "external-approve first round feedback", x.inputs[0].Feedback, "")
	if h.executor == nil {
		t.Fatal("external-approve: no review executor state")
	}
	eq(t, "external-approve executor name", h.executor.Name, "fixture-executor")
	eq(t, "external-approve executor session", h.executor.SessionID, "review-session-1")
	eq(t, "external-approve executor rounds", h.executor.Rounds, 1)

	dir := filepath.Join(in.Run.Dir, "executor-review")
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "material-json folder mode", st.Mode().Perm(), os.FileMode(0o700))
	data, err := os.ReadFile(filepath.Join(dir, "review-1-material.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m review.Material
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	eq(t, "material-json review", m.Review, 1)
	eq(t, "material-json tree", m.Tree, greenTree)
	eq(t, "material-json delivered", m.Delivered, true)
	eq(t, "material-json delivered round", m.Round, 1)
	eq(t, "material-json session", m.Session, "review-session-1")
	material, err := review.MaterialOf(in)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "material-json source bytes", m.Source.Bytes, len(material.Source))
	eq(t, "material-json source sha256", m.Source.SHA256, core.HashHex([]byte(material.Source)))
	for _, name := range []string{"review-1-authority.txt", "review-1-source.txt", "review-1-material.json"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "material-json mode "+name, st.Mode().Perm(), os.FileMode(0o600))
	}
	rounds := eventsNamed(t, h, "executor_round")
	eq(t, "external-approve round events", len(rounds), 1)
	eq(t, "external-approve round role", rounds[0]["role"], any(executor.RoleReview))
}

// approveExample is the end of every external feedback after a refused approve (or verdictless)
// submission: the example of an approve submission, then the closing request.
const approveExample = `. A valid example: {"verdict":"approve","findings":[]}. Submit a corrected structured verdict.`

// TestExternalReviewCorrectsAnInvalidVerdictOnce pins the external verdict rules: an invalid
// structured verdict is sent back as text up to three times in a row (the native reviewer's cap),
// the fourth consecutive one ends the review without a verdict (rejected_verdict_exhausted,
// review.InvalidError, count 4) and the Result carries its Invalid; the queued approve is never
// read (item external-invalid; kogen-build build/k_reviewretry_test.go).
func TestExternalReviewCorrectsAnInvalidVerdictOnce(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	bad := `{"verdict":"maybe","findings":[]}`
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(bad), structured(bad), structured(bad), structured(bad), structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 8).Review(context.Background(), in, h)
	wantError(t, "external-invalid", err, "candidate", "review_invalid")
	eq(t, "external-invalid rounds", len(x.inputs), 4)
	const feedback = "Not a valid verdict: submit_review needs verdict (approve or changes) and a findings list; verdict must be approve or changes but was a string with an unsupported value. A valid example: {\"verdict\":\"approve\",\"findings\":[]}. A valid example: {\"verdict\":\"approve\",\"findings\":[]}. Submit a corrected structured verdict."
	eq(t, "external-invalid first feedback", x.inputs[0].Feedback, "")
	for i := 1; i < 4; i++ {
		eq(t, fmt.Sprintf("external-invalid feedback %d", i), x.inputs[i].Feedback, feedback)
	}
	if res.Invalid == nil {
		t.Fatal("external-invalid: the review's Invalid is missing")
	}
	eq(t, "external-invalid reason", res.Invalid.Reason, "rejected_verdict_exhausted")
	eq(t, "external-invalid count", res.Invalid.RejectedVerdict, 4)
	eq(t, "external-invalid queued approve left", len(x.results), 1)
}

// TestExternalInvalidEventRecordsTheCappedProblems pins the final invalid event's
// shared recording cap while the caller receives every problem whole.
func TestExternalInvalidEventRecordsTheCappedProblems(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		count, runes int
	}{
		{"one problem of 500 runes", 1, 500},
		{"twelve problems", 12, 100},
		{"twelve problems of 500 runes", 12, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, h := newReview(t)
			var reqs, whole, capped []string
			for i := 1; i <= tc.count; i++ {
				const suffix = `" is not met: repair it, or submit changes with a blocking finding that quotes it`
				prefix := fmt.Sprintf(`requirement "R%d`, i)
				padding := strings.Repeat("é", tc.runes-len([]rune(prefix+suffix)))
				problem := prefix + padding + suffix
				whole = append(whole, problem)
				if i <= 10 {
					capped = append(capped, string([]rune(problem)[:min(tc.runes, 300)]))
				}
				reqs = append(reqs, fmt.Sprintf(`{"requirement":%q,"evidence":"none","ref":"","met":false}`, fmt.Sprintf("R%d", i)+padding))
			}
			bad := `{"verdict":"approve","findings":[],"requirements":[` + strings.Join(reqs, ",") + `]}`
			x := &fakeExecutor{t: t, results: []executor.RoundResult{
				structured(bad), structured(bad), structured(bad), structured(bad),
				structured(`{"verdict":"approve","findings":[]}`),
			}}
			res, err := review.NewExternal(x, externalDescriptor(), 8).Review(context.Background(), in, h)
			wantError(t, "invalid-event", err, "candidate", "review_invalid")
			eq(t, "rounds", len(x.inputs), 4)
			eq(t, "queued approve left", len(x.results), 1)
			if res.Invalid == nil {
				t.Fatal("the review's Invalid is missing")
			}
			eq(t, "reason", res.Invalid.Reason, "rejected_verdict_exhausted")
			deepEq(t, "whole hand-off", res.Invalid.Problems, whole)
			final := eventsNamed(t, h, "review")
			if len(final) != 1 {
				t.Fatalf("final review events: %d", len(final))
			}
			eq(t, "final verdict", final[0]["verdict"], any("invalid"))
			deepEq(t, "final capped problems", final[0]["problems"], any(capped))
			spent := eventsNamed(t, h, "review_allowance")
			if len(spent) != 3 {
				t.Fatalf("allowance events: %d", len(spent))
			}
			eq(t, "last allowance why", spent[2]["why"], any("rejected_verdict"))
			deepEq(t, "same as last allowance", final[0]["problems"], spent[2]["problems"])
		})
	}
}

// TestExternalThirdRefusedVerdictIsStillCorrected pins that three refused verdicts in a row are
// each corrected and a valid approve after them is accepted, with a rejected_verdict allowance
// event numbered 1, 2 and 3.
func TestExternalThirdRefusedVerdictIsStillCorrected(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{
		structured(`{"findings":[]}`), structured(`{"findings":[]}`), structured(`{"findings":[]}`), structured(`{"verdict":"approve","findings":[]}`),
	}}
	res, err := review.NewExternal(x, externalDescriptor(), 8).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "third-refusal verdict", res.Record.Verdict, "approve")
	if res.Invalid != nil {
		t.Fatalf("third-refusal: unexpected Invalid %+v", res.Invalid)
	}
	eq(t, "third-refusal rounds", len(x.inputs), 4)
	var counts []any
	for _, e := range eventsNamed(t, h, "review_allowance") {
		eq(t, "third-refusal why", e["why"], any("rejected_verdict"))
		counts = append(counts, e["rejected_verdicts"])
	}
	deepEq(t, "third-refusal counts", counts, []any{1, 2, 3})
}

// TestExternalReviewStopsAtTheRoundLimit pins the retry boundary after a rejected verdict:
// with maxRounds 1 the first round's invalid verdict sets up the correction, but no second
// round is permitted, so the review returns executor.RoundLimit(1) after exactly one round.
// The fake executor holds a second scripted result so an extra invocation is detected by its
// recorded inputs, not by exhausting its replies, and the account charges only the round that
// ran (item external-round-limit; ev-959b3006).
func TestExternalReviewStopsAtTheRoundLimit(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	const maxRounds = 1
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"verdict":"maybe","findings":[]}`), structured(`{"verdict":"maybe","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), maxRounds).Review(context.Background(), in, h)
	want := executor.RoundLimit(maxRounds)
	e := wantError(t, "external-round-limit", err, "candidate", "executor_round_limit")
	eq(t, "external-round-limit detail", e.Detail, want.Detail)
	eq(t, "external-round-limit exit", e.Exit, want.Exit)
	eq(t, "external-round-limit executor inputs", len(x.inputs), 1)
	if res.Account == nil {
		t.Fatal("external-round-limit: the stopped review has no Account")
	}
	eq(t, "external-round-limit requests", res.Account.Review.Requests, 1)
}

// TestExternalReviewHasNoResume pins that an external reviewer is never resumed: kogen-build
// starts a fresh review instead, and the seam refuses a resume (item external-resume;
// kogen-build build/review_lineup_test.go).
func TestExternalReviewHasNoResume(t *testing.T) {
	t.Parallel()
	_, err := (review.External{}).Resume(context.Background(), review.Input{}, nil)
	e := wantError(t, "external-resume", err, "candidate", "resume_refused")
	eq(t, "external-resume detail", e.Detail, "an independent review by an external executor cannot be resumed (resume capability: none)")
}

// TestExternalReviewRequirementsSkipTheProbeCheck pins that an external reviewer's approval citing
// a probe is accepted, as Kogen cannot see its tool calls, while an approval whose requirement has
// no evidence, or that cites acceptance in a pass that records it not run, is sent back with its
// problem (items external-requirements, validate-evidence).
func TestExternalReviewRequirementsSkipTheProbeCheck(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"sh probe.sh","met":true}]}`)}}
	ap, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "external-requirements verdict", ap.Record.Verdict, "approve")

	in, h = newReview(t)
	x = &fakeExecutor{t: t, results: []executor.RoundResult{
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`),
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"sh probe.sh","met":true}]}`)}}
	if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	eq(t, "external-requirements feedback", x.inputs[1].Feedback,
		`Not a valid verdict: requirement "R1" is not met: repair it, or submit changes with a blocking finding that quotes it`+approveExample)

	// A refused verdict lists nothing: the approval that follows may reword its requirement.
	in, h = newReview(t)
	x = &fakeExecutor{t: t, results: []executor.RoundResult{
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`),
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1a","evidence":"probe","ref":"sh probe.sh","met":true}]}`)}}
	ap, err = review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "external-requirements reworded verdict", ap.Record.Verdict, "approve")
	reqs, _ := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))["requirements"].([]any)
	eq(t, "external-requirements reworded record", len(reqs), 1)

	in, h = newReview(t)
	x = &fakeExecutor{t: t, results: []executor.RoundResult{
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"acceptance","ref":"S","met":true}]}`),
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"sh probe.sh","met":true}]}`)}}
	if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	eq(t, "external-acceptance feedback", x.inputs[1].Feedback,
		toldProblem(`requirement "R1" cites acceptance "S", which did not run on the current tree (not_run): naming a scenario is not evidence; cite a probe you ran with shell on the current tree that exercises the requirement, or, when nothing can verify it here, submit changes with a blocking finding that quotes the requirement and says its verification could not run`)+approveExample)

	// The locked copy check applies to the external path too: a green acceptance row without
	// rendered facts is refused naming the obligation, and the corrected row recording the exact
	// rendered facts is accepted and retained with its citation.
	in, h = newReview(t)
	in.Intent.Text = "# Fixture intent\n\n```kogen-locked-copy\n[{\"requirement\":\"R1\",\"surface\":\"app dialog\",\"copy\":\"Save\",\"role\":\"button\",\"name\":\"Save\"}]\n```\n"
	in.Evidence.Pass.Acceptance = &verify.Acceptance{Scenarios: []verify.ScenarioResult{{Name: "S", Status: "passed"}}}
	const rendered = `{"surface":"app dialog","copy":"Save","role":"button","name":"Save"}`
	x = &fakeExecutor{t: t, results: []executor.RoundResult{
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"acceptance","ref":"S","met":true}]}`),
		structured(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"acceptance","ref":"S","met":true,"rendered":` + rendered + `}]}`)}}
	ap, err = review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "external-locked verdict", ap.Record.Verdict, "approve")
	eq(t, "external-locked feedback", x.inputs[1].Feedback,
		toldProblem(lockedRendered("R1"))+approveExample)
	reqs, _ = readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))["requirements"].([]any)
	eq(t, "external-locked record rows", len(reqs), 1)
	deepEq(t, "external-locked retained rendered", reqs[0].(map[string]any)["rendered"],
		map[string]any{"surface": "app dialog", "copy": "Save", "role": "button", "name": "Save"})
}

// toldProblem is the correction text of one refused problem: the problem cut at 300 runes, as
// the review_allowance event records it, after the fixed opening.
func toldProblem(problem string) string {
	if r := []rune(problem); len(r) > 300 {
		problem = string(r[:300])
	}
	return "Not a valid verdict: " + problem
}

// TestExternalCorrectionTellsTheRecordedProblems pins that the correction of a refused external
// verdict tells the problems the review_allowance event records: the first 10, each cut at 300
// runes with no marker.
func TestExternalCorrectionTellsTheRecordedProblems(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		count, runes int
	}{
		{"one problem of 500 runes", 1, 500},
		{"twelve problems", 12, 100},
		{"twelve problems of 400 runes", 12, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, h := newReview(t)
			var reqs []string
			for i := 1; i <= tc.count; i++ {
				name := fmt.Sprintf("R%d", i)
				name += strings.Repeat("é", tc.runes-len([]rune(name))-len([]rune(`requirement "" is not met: repair it, or submit changes with a blocking finding that quotes it`)))
				reqs = append(reqs, fmt.Sprintf(`{"requirement":%q,"evidence":"none","ref":"","met":false}`, name))
			}
			bad := `{"verdict":"approve","findings":[],"requirements":[` + strings.Join(reqs, ",") + `]}`
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(bad), structured(`{"verdict":"approve","findings":[]}`)}}
			if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
				t.Fatal(err)
			}
			spent := eventsNamed(t, h, "review_allowance")
			eq(t, "allowance events", len(spent), 1)
			recorded, _ := spent[0]["problems"].([]string)
			want := min(tc.count, 10)
			eq(t, "recorded problems", len(recorded), want)
			feedback := x.inputs[1].Feedback
			body, ok := strings.CutPrefix(feedback, "Not a valid verdict: ")
			if !ok {
				t.Fatalf("feedback: %q", feedback)
			}
			body, ok = strings.CutSuffix(body, approveExample)
			if !ok {
				t.Fatalf("feedback: %q", feedback)
			}
			told := strings.Split(body, "; ")
			deepEq(t, "told equals recorded", told, recorded)
			for i, p := range told {
				eq(t, "told problem runes", len([]rune(p)), min(tc.runes, 300))
				if !strings.HasPrefix(p, fmt.Sprintf(`requirement "R%d`, i+1)) {
					t.Errorf("problem %d: %q", i+1, p)
				}
			}
		})
	}
}

// TestExternalRepairFeedbackListsRequirements pins that the executor's feedback after the
// candidate changed ends with the requirements an accepted submission already listed.
func TestExternalRepairFeedbackListsRequirements(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	rounds := 0
	in.Tools.Round = func(ctx context.Context, sess executor.Session, input executor.Input) (executor.RoundResult, error) {
		rounds++
		if rounds == 1 {
			writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
		}
		return sess.Round(ctx, input)
	}
	const two = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true},{"requirement":"R2","evidence":"test","ref":"t","met":true}]}`
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(two), structured(two)}}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	eq(t, "external-repair requests", len(x.inputs), 2)
	if !strings.HasSuffix(x.inputs[1].Feedback, "do not restart the whole critique."+repairListedHeader+"\n- R1\n- R2") {
		t.Errorf("external-repair feedback: %q", x.inputs[1].Feedback)
	}
}

// TestExternalApproveWithBlockingFindingsNamesThem exercises the correction route:
// one refusal names only blocking findings and the corrected notes are accepted.
func TestExternalApproveWithBlockingFindingsNamesThem(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	const bad = `{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"first"},{"path":"deleted.txt","line":1,"severity":"note","message":"note"},{"path":"./app.txt","line":1,"severity":"blocking","message":"second"}]}`
	good := strings.ReplaceAll(bad, `"blocking"`, `"note"`)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(bad), structured(good)}}
	res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "corrected verdict", res.Record.Verdict, "approve")
	deepEq(t, "corrected findings", res.Record.Findings, []map[string]any{
		{"path": "app.txt", "line": json.Number("1"), "severity": "note", "message": "first"},
		{"path": "deleted.txt", "line": json.Number("1"), "severity": "note", "message": "note"},
		{"path": "app.txt", "line": json.Number("1"), "severity": "note", "message": "second"},
	})
	eq(t, "rounds", len(x.inputs), 2)
	const problem = "an approve verdict cannot have blocking findings: app.txt:1, ./app.txt:1. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding"
	eq(t, "correction feedback", x.inputs[1].Feedback, "Not a valid verdict: "+problem+approveExample)
	spent := eventsNamed(t, h, "review_allowance")
	eq(t, "allowance events", len(spent), 1)
	eq(t, "allowance reason", spent[0]["why"], any("rejected_verdict"))
	eq(t, "rejected verdict count", spent[0]["rejected_verdicts"], any(1))
	deepEq(t, "one problem", spent[0]["problems"], any([]string{problem}))
	var shown []string
	for _, line := range h.progress {
		if strings.Contains(line, "verdict not accepted") {
			shown = append(shown, line)
		}
	}
	eq(t, "refusal progress count", len(shown), 1)
	if !strings.HasPrefix(shown[0], "kogen: review 1: verdict not accepted: an approve verdict cannot have blocking findings: app.txt:1, ./app.txt:1.") {
		t.Fatalf("refusal progress: %q", shown[0])
	}
}

// TestExternalRejectedVerdictRecordsItsProblems pins that a rejected structured verdict records
// the problems sent back in its review_allowance event, shows its problem in the progress once,
// and leaves the later approval unchanged.
func TestExternalRejectedVerdictRecordsItsProblems(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"findings":[]}`), structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "rejected-problems verdict", res.Record.Verdict, "approve")
	const problem = "submit_review needs verdict (approve or changes) and a findings list; verdict must be approve or changes but was missing. A valid example: {\"verdict\":\"approve\",\"findings\":[]}"
	spent := eventsNamed(t, h, "review_allowance")
	eq(t, "rejected-problems allowance events", len(spent), 1)
	eq(t, "rejected-problems why", spent[0]["why"], any("rejected_verdict"))
	deepEq(t, "rejected-problems problems", spent[0]["problems"], any([]string{problem}))
	eq(t, "rejected-problems feedback", x.inputs[1].Feedback, "Not a valid verdict: "+problem+approveExample)
	var shown []string
	for _, line := range h.progress {
		if strings.HasPrefix(line, "kogen: review 1: verdict not accepted") {
			shown = append(shown, line)
		}
	}
	const shownProblem = "submit_review needs verdict (approve or changes) and a findings list; verdict must be approve or changes but was missing. A valid example: ..."
	deepEq(t, "rejected-problems progress", shown, []string{"kogen: review 1: verdict not accepted: " + shownProblem})
}

// rejectedRequirements is an approve verdict whose n requirements each lack evidence, so the
// verdict is rejected with n problems.
func rejectedRequirements(n int) string {
	var reqs []string
	for i := 1; i <= n; i++ {
		reqs = append(reqs, fmt.Sprintf(`{"requirement":"R%d","evidence":"none","ref":"","met":false}`, i))
	}
	return `{"verdict":"approve","findings":[],"requirements":[` + strings.Join(reqs, ",") + `]}`
}

func shownRejections(h *fakeEnv) []string {
	var shown []string
	remaining := 0
	for _, line := range h.progress {
		if strings.HasPrefix(line, "kogen: review 1: verdict not accepted") {
			shown = append(shown, line)
			remaining = 0
			fmt.Sscanf(line, "kogen: review 1: verdict not accepted (%d problems)", &remaining)
		} else if remaining > 0 {
			shown = append(shown, line)
			remaining--
		}
	}
	return shown
}

// TestExternalRejectedVerdictLineNamesTheProblemTotal pins that several problems name their
// full total in the progress header, never the capped one, show every problem in order, and
// that an exhausted rejection writes its header and problems too.
func TestExternalRejectedVerdictLineNamesTheProblemTotal(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(rejectedRequirements(12)), structured(`{"verdict":"approve","findings":[]}`)}}
	if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	want := []string{"kogen: review 1: verdict not accepted (12 problems)"}
	for i := 1; i <= 12; i++ {
		want = append(want, fmt.Sprintf(`requirement "R%d" is not met: repair it, or submit changes with a blocking finding that quotes it`, i))
	}
	deepEq(t, "twelve-problems progress", shownRejections(h), want)

	in, h = newReview(t)
	x = &fakeExecutor{t: t, results: []executor.RoundResult{structured(rejectedRequirements(2)), structured(rejectedRequirements(2)), structured(rejectedRequirements(2)), structured(rejectedRequirements(2))}}
	_, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	wantError(t, "exhausted-external", err, "candidate", "review_invalid")
	want = nil
	for range 4 {
		want = append(want, "kogen: review 1: verdict not accepted (2 problems)",
			`requirement "R1" is not met: repair it, or submit changes with a blocking finding that quotes it`,
			`requirement "R2" is not met: repair it, or submit changes with a blocking finding that quotes it`)
	}
	deepEq(t, "exhausted-external progress", shownRejections(h), want)
}

// TestSharedTestSupportRuleOncePerRoute pins that the one-session external task carries the
// shared test support rule once, and that a candidate with no changed shared test support gets no
// `shared test support changed:` line.
func TestSharedTestSupportRuleOncePerRoute(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"verdict":"approve","findings":[]}`)}}
	if _, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	text := x.tasks[0].Brief.Stable + x.tasks[0].Brief.Dynamic
	eq(t, "rule count", strings.Count(text, review.SharedTestSupportRule), 1)
	eq(t, "line count", strings.Count(text, "shared test support changed:"), strings.Count(review.SharedTestSupportRule, "shared test support changed:"))
	if !strings.Contains(review.ReviewerInstructions(), review.SharedTestSupportRule+"\n") || strings.Count(review.ReviewerInstructions(), review.SharedTestSupportRule) != 1 {
		t.Error("the native instructions do not carry the rule once")
	}
}

// TestExternalReviewRemindsOnceAfterARoundWithoutAVerdict pins that the first round of an external
// review that ends without a verdict is answered with the reviewer reminder as the next round's
// feedback and a no_tool_turn allowance event (no-tool count 1), and a valid approve after it is
// accepted (item external-no-verdict).
func TestExternalReviewRemindsOnceAfterARoundWithoutAVerdict(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{noVerdict(), structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "no-verdict verdict", res.Record.Verdict, "approve")
	if res.Invalid != nil {
		t.Fatalf("no-verdict: unexpected Invalid %+v", res.Invalid)
	}
	eq(t, "no-verdict rounds", len(x.inputs), 2)
	eq(t, "no-verdict first feedback", x.inputs[0].Feedback, "")
	eq(t, "no-verdict reminder", x.inputs[1].Feedback, "Not a valid verdict: the reviewer ended its round without a verdict. Call submit_review.")
	events := eventsNamed(t, h, "review_allowance")
	eq(t, "no-verdict allowance events", len(events), 1)
	eq(t, "no-verdict why", events[0]["why"], any("no_tool_turn"))
	eq(t, "no-verdict count", events[0]["no_tool_reminders"], any(1))
	eq(t, "no-verdict tool choice events", len(eventsNamed(t, h, "review_tool_choice")), 0)
}

// TestExternalSecondRoundWithoutAVerdictEndsTheReview pins that a second round without a verdict
// ends the review as candidate/review_invalid with reason executor_no_call and no-tool count 1,
// without reading the queued approve (item external-no-verdict).
func TestExternalSecondRoundWithoutAVerdictEndsTheReview(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{noVerdict(), noVerdict(), structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	wantError(t, "no-verdict-twice", err, "candidate", "review_invalid")
	eq(t, "no-verdict-twice rounds", len(x.inputs), 2)
	if res.Invalid == nil {
		t.Fatal("no-verdict-twice: the review's Invalid is missing")
	}
	eq(t, "no-verdict-twice reason", res.Invalid.Reason, "executor_no_call")
	eq(t, "no-verdict-twice count", res.Invalid.NoToolReminder, 1)
	eq(t, "no-verdict-twice queued approve left", len(x.results), 1)
}

// TestExternalReminderAndRefusedVerdictAllowancesAreSeparate pins that a round without a verdict
// after a refused verdict still gets its reminder, and that neither kind of turn uses up the other's
// allowance (item external-no-verdict).
func TestExternalReminderAndRefusedVerdictAllowancesAreSeparate(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"findings":[]}`), noVerdict(), structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "separate verdict", res.Record.Verdict, "approve")
	eq(t, "separate rounds", len(x.inputs), 3)
	if !strings.HasSuffix(x.inputs[2].Feedback, "Call submit_review.") {
		t.Fatalf("separate: the third round's feedback %q is not the reminder", x.inputs[2].Feedback)
	}
	var whys []any
	for _, e := range eventsNamed(t, h, "review_allowance") {
		whys = append(whys, e["why"])
	}
	deepEq(t, "separate allowance events", whys, []any{"rejected_verdict", "no_tool_turn"})
}

// TestExternalReminderGrantsNoRoundBeyondTheLimit pins that the round limit is checked before the
// reminder's round: with a cap of 1 a round without a verdict returns executor.RoundLimit(1) after
// exactly one round (item external-round-limit).
func TestExternalReminderGrantsNoRoundBeyondTheLimit(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{noVerdict(), structured(`{"verdict":"approve","findings":[]}`)}}
	_, err := review.NewExternal(x, externalDescriptor(), 1).Review(context.Background(), in, h)
	e := wantError(t, "no-verdict-limit", err, "candidate", "executor_round_limit")
	eq(t, "no-verdict-limit detail", e.Detail, executor.RoundLimit(1).Detail)
	eq(t, "no-verdict-limit rounds", len(x.inputs), 1)
}

// A reminder must not consume any of the three refused-verdict corrections.
func TestExternalReminderDoesNotConsumeRefusedVerdictCorrections(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	bad := structured(`{"findings":[]}`)
	x := &fakeExecutor{t: t, results: []executor.RoundResult{noVerdict(), bad, bad, bad, structured(`{"verdict":"approve","findings":[]}`)}}
	res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "verdict after reminder and three refusals", res.Record.Verdict, "approve")
	eq(t, "rounds after reminder and three refusals", len(x.inputs), 5)
	var whys, counts []any
	for _, e := range eventsNamed(t, h, "review_allowance") {
		whys = append(whys, e["why"])
		counts = append(counts, e["rejected_verdicts"])
	}
	deepEq(t, "allowances", whys, []any{"no_tool_turn", "rejected_verdict", "rejected_verdict", "rejected_verdict"})
	deepEq(t, "refusal counts", counts, []any{0, 1, 2, 3})
}

// TestExternalRefusesAFindingWithABlankMessage exercises refusal, correction feedback,
// and exact preservation of accepted messages through the external reviewer.
func TestExternalRefusesAFindingWithABlankMessage(t *testing.T) {
	t.Parallel()
	const shape = "finding 2: message must be a string; each finding needs path (string), line (integer), severity (blocking or note) and message"
	for _, tc := range []struct {
		name, verdict, severity, message string
		mixed                            bool
	}{
		{"empty blocking", "changes", "blocking", "", false},
		{"whitespace blocking", "changes", "blocking", " \t ", false},
		{"empty note", "approve", "note", "", false},
		{"whitespace note", "approve", "note", " \t ", false},
		{"changes note", "changes", "note", "", false},
		{"two problems", "changes", "blocking", " \t ", true},
		{"padded", "changes", "blocking", "  needs a test  ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			finding := map[string]any{"path": "app.txt", "line": 1, "severity": tc.severity, "message": tc.message}
			findings := []any{finding}
			if tc.mixed {
				findings = append(findings, map[string]any{"path": "app.txt", "line": 9, "severity": "blocking", "message": 5})
			}
			if tc.verdict == "changes" && tc.severity == "note" {
				findings = append(findings, map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "the defect"})
			}
			args := map[string]any{"verdict": tc.verdict, "findings": findings}
			if tc.verdict == "changes" {
				args["cannot_repair"] = "scoped repair cannot proceed"
			}
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			const corrected = `{"verdict":"approve","findings":[]}`
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(corrected)}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			if strings.TrimSpace(tc.message) != "" {
				wantError(t, "padded blocking verdict", err, "candidate", "review_blocked")
			} else if err != nil {
				t.Fatal(err)
			}
			if res.Invalid != nil {
				t.Fatalf("unexpected invalid: %+v", res.Invalid)
			}
			if strings.TrimSpace(tc.message) != "" {
				eq(t, "padded rounds", len(x.inputs), 1)
				eq(t, "padded verdict", res.Record.Verdict, "changes")
				eq(t, "padded message", res.Record.Findings[0]["message"], any(tc.message))
				eq(t, "padded rejections", len(eventsNamed(t, h, "review_allowance")), 0)
				eq(t, "padded progress", len(shownRejections(h)), 0)
				return
			}
			if len(x.inputs) != 2 {
				t.Fatalf("corrected rounds: got %d, want 2", len(x.inputs))
			}
			eq(t, "corrected verdict", res.Record.Verdict, "approve")
			eq(t, "corrected findings", len(res.Record.Findings), 0)
			problems := []string{"app.txt:1: message is empty"}
			wantProgress := []string{"kogen: review 1: verdict not accepted: " + problems[0]}
			if tc.mixed {
				problems = append(problems, shape)
				wantProgress = append([]string{"kogen: review 1: verdict not accepted (2 problems)"}, problems...)
			}
			deepEq(t, "refusal progress", shownRejections(h), wantProgress)
			example := approveExample
			if tc.verdict == "changes" {
				example = `. A valid example: {"verdict":"changes","cannot_repair":"why scoped repair cannot proceed","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"the concrete defect"}]}. Submit a corrected structured verdict.`
			}
			eq(t, "correction feedback", x.inputs[1].Feedback, "Not a valid verdict: "+strings.Join(problems, "; ")+example)
			events := eventsNamed(t, h, "review_allowance")
			if len(events) != 1 {
				t.Fatalf("allowance events: %v", events)
			}
			eq(t, "rejection count", events[0]["rejected_verdicts"], any(1))
			deepEq(t, "refused problems", events[0]["problems"], any(problems))
		})
	}
}

// TestExternalRefusesAFindingWithABlankPath pins the refusal of a finding whose path is
// empty or whitespace-only by its position, through the progress line, the correction
// feedback and the recorded problems, with a later problem still told after it.
func TestExternalRefusesAFindingWithABlankPath(t *testing.T) {
	t.Parallel()
	const shape = "finding 2: line must be an integer; each finding needs path (string), line (integer), severity (blocking or note) and message"
	good := func(line int) map[string]any {
		return map[string]any{"path": "app.txt", "line": line, "severity": "blocking", "message": "the defect"}
	}
	for _, tc := range []struct {
		name     string
		findings []any
		problems []string
	}{
		{"empty first", []any{map[string]any{"path": "", "line": 1, "severity": "blocking", "message": "the defect"}}, []string{"finding 1: path is empty"}},
		{"spaces and tabs second", []any{good(1), map[string]any{"path": "  \t ", "line": 1, "severity": "note", "message": "a note"}}, []string{"finding 2: path is empty"}},
		{"blank then bad line", []any{map[string]any{"path": "", "line": 1, "severity": "blocking", "message": "the defect"}, map[string]any{"path": "app.txt", "line": "x", "severity": "blocking", "message": "another"}}, []string{"finding 1: path is empty", shape}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			raw, err := json.Marshal(map[string]any{"verdict": "changes", "cannot_repair": "scoped repair cannot proceed", "findings": tc.findings})
			if err != nil {
				t.Fatal(err)
			}
			corrected, err := json.Marshal(map[string]any{"verdict": "changes", "cannot_repair": "scoped repair cannot proceed", "findings": []any{good(1)}})
			if err != nil {
				t.Fatal(err)
			}
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(string(corrected))}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			wantError(t, "corrected blocking verdict", err, "candidate", "review_blocked")
			if res.Invalid != nil {
				t.Fatalf("unexpected invalid: %+v", res.Invalid)
			}
			eq(t, "rounds", len(x.inputs), 2)
			wantProgress := []string{"kogen: review 1: verdict not accepted: " + tc.problems[0]}
			if len(tc.problems) > 1 {
				wantProgress = append([]string{fmt.Sprintf("kogen: review 1: verdict not accepted (%d problems)", len(tc.problems))}, tc.problems...)
			}
			deepEq(t, "refusal progress", shownRejections(h), wantProgress)
			feedback := x.inputs[1].Feedback
			if !strings.HasPrefix(feedback, "Not a valid verdict: "+strings.Join(tc.problems, "; ")) {
				t.Fatalf("correction feedback: %q", feedback)
			}
			events := eventsNamed(t, h, "review_allowance")
			if len(events) != 1 {
				t.Fatalf("allowance events: %v", events)
			}
			eq(t, "rejection count", events[0]["rejected_verdicts"], any(1))
			deepEq(t, "refused problems", events[0]["problems"], any(tc.problems))
			if strings.Contains(feedback, "is not a file of the repository") {
				t.Fatalf("generic path problem told: %q", feedback)
			}
			if tc.name == "spaces and tabs second" && strings.Contains(feedback, "finding 1") {
				t.Fatalf("valid finding named: %q", feedback)
			}
		})
	}
}

// TestExternalRefusesARequirementWithABlankText pins the correction route and
// preservation of the corrected requirement without retaining refused rows.
func TestExternalRefusesARequirementWithABlankText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, verdict, blank string
		row                  int
	}{
		{"approve spaces", "approve", "   ", 1},
		{"changes tab and newline", "changes", "\t\n", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			entry := func(text string) review.Requirement {
				return review.Requirement{Requirement: text, Evidence: "test", Ref: "t", Met: true}
			}
			reqs := []review.Requirement{entry(tc.blank)}
			if tc.row == 2 {
				reqs = append([]review.Requirement{entry("Totals are rounded")}, reqs...)
			}
			args := map[string]any{"verdict": tc.verdict, "findings": []any{}, "requirements": reqs}
			if tc.verdict == "changes" {
				args["cannot_repair"] = "scoped repair cannot proceed"
				args["findings"] = []any{map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "the defect"}}
			}
			encode := func() executor.RoundResult {
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				return structured(string(raw))
			}
			bad := encode()
			want := []review.Requirement{entry("  Totals are rounded  ")}
			args["requirements"] = want
			x := &fakeExecutor{t: t, results: []executor.RoundResult{bad, encode()}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			if tc.verdict == "changes" {
				wantError(t, "corrected changes", err, "candidate", "review_blocked")
			} else if err != nil {
				t.Fatal(err)
			}
			if len(x.inputs) != 2 {
				t.Fatalf("rounds: got %d, want 2", len(x.inputs))
			}
			if res.Invalid != nil {
				t.Fatalf("unexpected invalid: %+v", res.Invalid)
			}
			eq(t, "corrected verdict", res.Record.Verdict, tc.verdict)
			raw, err := os.ReadFile(filepath.Join(in.Run.Dir, review.File(1)))
			if err != nil {
				t.Fatal(err)
			}
			var retained struct {
				Requirements []review.Requirement `json:"requirements"`
			}
			if err := json.Unmarshal(raw, &retained); err != nil {
				t.Fatal(err)
			}
			deepEq(t, "only corrected requirements retained", retained.Requirements, want)
			problem := fmt.Sprintf("requirements row %d: requirement must be a non-empty string", tc.row)
			shown := shownRejections(h)
			if len(shown) != 1 || !strings.HasPrefix(shown[0], "kogen: review 1: verdict not accepted: "+problem) {
				t.Fatalf("refusal progress: %v", shown)
			}
			feedback := x.inputs[1].Feedback
			if !strings.HasPrefix(feedback, "Not a valid verdict: "+problem+"; requirements must be a JSON array") || !strings.Contains(feedback, ". A valid example: ") {
				t.Fatalf("correction feedback: %s", feedback)
			}
			if tc.row == 2 {
				for _, text := range []string{shown[0], feedback} {
					if strings.Contains(text, "requirements row 1") || strings.Contains(text, "Totals are rounded") {
						t.Fatalf("valid first row blamed: %s", text)
					}
				}
			}
			spent := eventsNamed(t, h, "review_allowance")
			if len(spent) != 1 {
				t.Fatalf("allowance events: %v", spent)
			}
			eq(t, "rejection reason", spent[0]["why"], any("rejected_verdict"))
			eq(t, "rejection count", spent[0]["rejected_verdicts"], any(1))
		})
	}
}

// TestExternalRefusesARequirementWithABlankRef pins the correction route and
// preservation of the corrected requirement without retaining refused rows.
func TestExternalRefusesARequirementWithABlankRef(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, verdict, evidence, blank string
		laterBad                       bool
		row                            int
	}{
		{"approve spaces", "approve", "test", "   ", false, 1},
		{"approve tab second row", "approve", "acceptance", "\t", false, 2},
		{"first bad row only", "approve", "test", "   ", true, 1},
		{"changes spaces", "changes", "probe", "  ", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			entry := func(ref string) review.Requirement {
				return review.Requirement{Requirement: "Totals are rounded", Evidence: "test", Ref: ref, Met: true}
			}
			badRow := map[string]any{"requirement": "Tax is shown", "evidence": tc.evidence, "ref": tc.blank, "met": true}
			if tc.verdict == "changes" {
				badRow["met"] = false
			}
			reqs := []any{badRow}
			if tc.row == 2 {
				reqs = append([]any{entry("t")}, reqs...)
			}
			if tc.laterBad {
				reqs = append(reqs, map[string]any{"requirement": "Later requirement", "evidence": "test", "ref": "t", "met": "yes"})
			}
			args := map[string]any{"verdict": tc.verdict, "findings": []any{}, "requirements": reqs}
			if tc.verdict == "changes" {
				args["cannot_repair"] = "scoped repair cannot proceed"
				args["findings"] = []any{map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "Tax is shown is not met"}}
			}
			encode := func() executor.RoundResult {
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				return structured(string(raw))
			}
			bad := encode()
			want := []review.Requirement{entry("  t  ")}
			if tc.row == 2 {
				want[0].Requirement = "Tax is shown"
				want = append([]review.Requirement{entry("t")}, want...)
			}
			if tc.verdict == "changes" {
				want = []review.Requirement{{Requirement: "Tax is shown", Evidence: "probe", Ref: "sh probe.sh", Met: false}}
			}
			args["requirements"] = want
			x := &fakeExecutor{t: t, results: []executor.RoundResult{bad, encode()}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			if tc.verdict == "changes" {
				wantError(t, "corrected changes", err, "candidate", "review_blocked")
			} else if err != nil {
				t.Fatal(err)
			}
			if len(x.inputs) != 2 {
				t.Fatalf("rounds: got %d, want 2", len(x.inputs))
			}
			if res.Invalid != nil {
				t.Fatalf("unexpected invalid: %+v", res.Invalid)
			}
			eq(t, "corrected verdict", res.Record.Verdict, tc.verdict)
			raw, err := os.ReadFile(filepath.Join(in.Run.Dir, review.File(1)))
			if err != nil {
				t.Fatal(err)
			}
			var retained struct {
				Requirements []review.Requirement `json:"requirements"`
			}
			if err := json.Unmarshal(raw, &retained); err != nil {
				t.Fatal(err)
			}
			deepEq(t, "only corrected requirements retained", retained.Requirements, want)
			problem := fmt.Sprintf("requirements row %d: a ref is required unless evidence is none", tc.row)
			shown := shownRejections(h)
			if len(shown) != 1 || !strings.HasPrefix(shown[0], "kogen: review 1: verdict not accepted: "+problem) {
				t.Fatalf("refusal progress: %v", shown)
			}
			feedback := x.inputs[1].Feedback
			if !strings.HasPrefix(feedback, "Not a valid verdict: "+problem+"; requirements must be a JSON array") || !strings.Contains(feedback, ". A valid example: ") {
				t.Fatalf("correction feedback: %s", feedback)
			}
			if tc.row == 2 {
				for _, text := range []string{shown[0], feedback} {
					if strings.Contains(text, "requirements row 1") || strings.Contains(text, "Totals are rounded") {
						t.Fatalf("valid first row blamed: %s", text)
					}
				}
			}
			if tc.laterBad {
				for _, text := range []string{shown[0], feedback} {
					for _, forbidden := range []string{"requirements row 2", "met must be a boolean", "Later requirement"} {
						if strings.Contains(text, forbidden) {
							t.Fatalf("later bad row disclosed: %s", text)
						}
					}
				}
			}
			spent := eventsNamed(t, h, "review_allowance")
			if len(spent) != 1 {
				t.Fatalf("allowance events: %v", spent)
			}
			eq(t, "rejection reason", spent[0]["why"], any("rejected_verdict"))
			eq(t, "rejection count", spent[0]["rejected_verdicts"], any(1))
		})
	}
}

func TestExternalRefusesAFindingPastTheEndOfItsFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text, verdict, severity string
		line, count                   int
		mixed, accepted               bool
	}{
		{"blocking", strings.Repeat("code\n", 20), "changes", "blocking", 21, 20, false, false},
		{"note", strings.TrimSuffix(strings.Repeat("code\n", 20), "\n"), "approve", "note", 500, 20, false, false},
		{"changes note", strings.Repeat("code\n", 20), "changes", "note", 21, 20, true, false},
		{"approve blocking", strings.Repeat("code\n", 20), "approve", "blocking", 21, 20, false, false},
		{"mixed", strings.Repeat("code\n", 20), "changes", "blocking", 40, 20, true, false},
		{"last newline", strings.Repeat("code\n", 20), "changes", "blocking", 20, 20, false, true},
		{"last no newline", strings.TrimSuffix(strings.Repeat("code\n", 20), "\n"), "changes", "blocking", 20, 20, false, true},
		{"empty", "", "approve", "note", 1, 0, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), tc.text)
			tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
			if err != nil {
				t.Fatal(err)
			}
			in.Candidate.Tree, in.Evidence.Pass.Tree = tree, tree
			findings := []any{map[string]any{"path": "app.txt", "line": tc.line, "severity": tc.severity, "message": "outside"}}
			if tc.mixed {
				findings = append([]any{map[string]any{"path": "app.txt", "line": 3, "severity": "blocking", "message": "inside"}}, findings...)
			}
			raw, err := json.Marshal(map[string]any{"verdict": tc.verdict, "cannot_repair": "scoped repair cannot proceed", "findings": findings})
			if err != nil {
				t.Fatal(err)
			}
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(`{"verdict":"approve","findings":[]}`)}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			if tc.accepted {
				wantError(t, "accepted blocking finding", err, "candidate", "review_blocked")
				eq(t, "rounds", len(x.inputs), 1)
				eq(t, "recorded findings", len(res.Record.Findings), 1)
				eq(t, "last line", res.Record.Findings[0]["line"], any(json.Number(fmt.Sprint(tc.line))))
				eq(t, "rejections", len(shownRejections(h)), 0)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(x.inputs) != 2 || res.Invalid != nil {
				t.Fatalf("correction: rounds=%d invalid=%+v", len(x.inputs), res.Invalid)
			}
			eq(t, "corrected verdict", res.Record.Verdict, "approve")
			eq(t, "no refused findings recorded", len(res.Record.Findings), 0)
			problem := fmt.Sprintf("app.txt:%d: line is past the end of the file, which has %d lines", tc.line, tc.count)
			problems := []string{problem}
			wantProgress := []string{"kogen: review 1: verdict not accepted: " + problem}
			if tc.verdict == "approve" && tc.severity == "blocking" {
				problems = append(problems, fmt.Sprintf("an approve verdict cannot have blocking findings: app.txt:%d. Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding", tc.line))
				wantProgress = []string{"kogen: review 1: verdict not accepted (2 problems)", problem,
					fmt.Sprintf("an approve verdict cannot have blocking findings: app.txt:%d. Set the blocking findings to severity note, or submit a changes verdict with at least one ...", tc.line)}
			}
			deepEq(t, "progress", shownRejections(h), wantProgress)
			if !strings.HasPrefix(x.inputs[1].Feedback, "Not a valid verdict: "+strings.Join(problems, "; ")+".") {
				t.Fatalf("feedback: %s", x.inputs[1].Feedback)
			}
			events := eventsNamed(t, h, "review_allowance")
			if len(events) != 1 {
				t.Fatalf("rejections: %v", events)
			}
			deepEq(t, "only invalid findings named", events[0]["problems"], any(problems))
		})
	}
}

// The full note list and way out survive both correction feedback and progress,
// including when the diagnostic exceeds the ordinary problem display caps.
func TestExternalChangesWithoutBlockingNamesTheWayOut(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 2, 40} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			in, h := newReview(t)
			notes := []map[string]any{}
			locations := []string{}
			for i := 0; i < count; i++ {
				notes = append(notes, map[string]any{"path": "./app.txt", "line": 1, "severity": "note", "message": fmt.Sprintf("note %d", i)})
				locations = append(locations, "./app.txt:1")
			}
			raw, err := json.Marshal(map[string]any{"verdict": "changes", "findings": notes})
			if err != nil {
				t.Fatal(err)
			}
			corrected := `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"defect"}]}`
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(corrected)}}
			res, err := review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
			wantError(t, "corrected changes", err, "candidate", "review_blocked")
			eq(t, "rounds", len(x.inputs), 2)
			eq(t, "verdict", res.Record.Verdict, "changes")
			eq(t, "findings", len(res.Record.Findings), 1)
			eq(t, "blocking", res.Record.Findings[0]["severity"], any("blocking"))
			problem := "a changes verdict needs at least one blocking finding"
			if count == 0 {
				problem += ". Add a finding with severity blocking, or submit an approve verdict"
			} else {
				problem += ". Note findings: " + strings.Join(locations, ", ") + ". Raise one of them to severity blocking, or submit an approve verdict"
			}
			if !strings.HasPrefix(x.inputs[1].Feedback, "Not a valid verdict: "+problem+". A valid example: ") {
				t.Fatalf("feedback: %s", x.inputs[1].Feedback)
			}
			deepEq(t, "progress", shownRejections(h), []string{"kogen: review 1: verdict not accepted: " + problem})
			spent := eventsNamed(t, h, "review_allowance")
			if len(spent) != 1 {
				t.Fatalf("allowances: %v", spent)
			}
			eq(t, "reason", spent[0]["why"], any("rejected_verdict"))
			eq(t, "count", spent[0]["rejected_verdicts"], any(1))
			deepEq(t, "problems", spent[0]["problems"], any([]string{problem}))
		})
	}
}

// Even when many finding problems precede it, correction feedback retains the way out.
func TestExternalChangesWayOutAfterManyFindingProblems(t *testing.T) {
	in, h := newReview(t)
	notes := make([]map[string]any, 11)
	for i := range notes {
		notes[i] = map[string]any{"path": "", "line": 1, "severity": "note", "message": "note"}
	}
	raw, err := json.Marshal(map[string]any{"verdict": "changes", "findings": notes})
	if err != nil {
		t.Fatal(err)
	}
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(string(raw)), structured(`{"verdict":"approve","findings":[]}`)}}
	_, err = review.NewExternal(x, externalDescriptor(), 6).Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.inputs) != 2 || !strings.Contains(x.inputs[1].Feedback, "finding 11. Raise one of them to severity blocking, or submit an approve verdict") {
		t.Fatalf("feedback: %+v", x.inputs)
	}
	spent := eventsNamed(t, h, "review_allowance")
	if len(spent) != 1 || !strings.Contains(fmt.Sprint(spent[0]["problems"]), "finding 11. Raise one of them to severity blocking, or submit an approve verdict") {
		t.Fatalf("allowances: %v", spent)
	}
}

// TestExternalReviewDesignReferenceImageGateAndValidation pins External.Review's image-delivery
// gate and comparison-row validation when the approved Intent declares kogen-design-reference:
// Images: false stops before starting any executor session with no verdict and a stop error
// naming the executor and kogen-design-reference; Images: true validates comparison rows and
// retains them in review-<n>.json; Intents without a block remain unaffected even with Images: false.
func TestExternalReviewDesignReferenceImageGateAndValidation(t *testing.T) {
	t.Parallel()
	const (
		refFile = "a.png"
		refSHA  = "1111111111111111111111111111111111111111111111111111111111111111"
		capSHA  = "2222222222222222222222222222222222222222222222222222222222222222"
	)
	block := "\n```kogen-design-reference\n" +
		`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary screen","capture":"` + refFile + `"}]` + "\n```\n"

	t.Run("Images false stops before starting session", func(t *testing.T) {
		t.Parallel()
		in, h := newReview(t)
		in.Intent.Text += block
		desc := externalDescriptor()
		desc.Name = "text-only-executor"
		desc.RoleCapabilities = map[string]executor.RoleCapabilities{
			executor.RoleReview: {Images: false},
		}
		x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"verdict":"approve","findings":[]}`)}}
		res, err := review.NewExternal(x, desc, 4).Review(context.Background(), in, h)
		se := wantError(t, "images-unsupported", err, "candidate", "review_images_unsupported")
		eq(t, "verdict", res.Record.Verdict, "")
		eq(t, "executor starts", x.starts, 0)
		if !strings.Contains(se.Detail, "text-only-executor") || !strings.Contains(se.Detail, "kogen-design-reference") {
			t.Errorf("got detail %q, want executor name and kogen-design-reference", se.Detail)
		}
	})

	t.Run("Images true validates comparison rows and records difference", func(t *testing.T) {
		t.Parallel()
		in, h := newReview(t)
		in.Intent.Text += strings.Replace(block, `"}]`, `","accepted_differences":[{"difference":"Button spacing is tighter.","decision":"dec-spacing"}]}]`, 1)
		writeFile(t, filepath.Join(in.Candidate.Root, ".kogen", "local", "knowledge", "review.md"),
			"## Intentional omissions\n\n### Tighter button spacing (dec-spacing, accepted decision)\n")
		in.Evidence.Pass.Acceptance = &verify.Acceptance{
			Status: 0,
			Captures: &verify.AcceptanceCaptures{
				Kept: []verify.KeptCapture{{
					Name:   refFile,
					Path:   ".kogen/local/runs/run/captures/a.png",
					SHA256: capSHA,
					Size:   10,
					Tree:   in.Evidence.Pass.Tree,
				}},
			},
		}
		desc := externalDescriptor()
		desc.RoleCapabilities = map[string]executor.RoleCapabilities{
			executor.RoleReview: {Images: true},
		}
		valid := fmt.Sprintf(`{"verdict":"approve","findings":[],"design_references":[{"file":%q,"reference_sha256":%q,"capture_sha256":%q,"capture_tree":%q,"same":"no","differences":["Button spacing is tighter."]}]}`,
			refFile, refSHA, capSHA, in.Evidence.Pass.Tree)
		x := &fakeExecutor{t: t, results: []executor.RoundResult{
			structured(`{"verdict":"approve","findings":[]}`),
			structured(valid),
		}}
		res, err := review.NewExternal(x, desc, 4).Review(context.Background(), in, h)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "verdict", res.Record.Verdict, "approve")
		eq(t, "rounds", len(x.inputs), 2)
		if !strings.Contains(x.inputs[1].Feedback, refFile) {
			t.Errorf("got feedback %q, want it to name %q", x.inputs[1].Feedback, refFile)
		}
		raw, err := os.ReadFile(filepath.Join(h.dir, review.File(1)))
		if err != nil {
			t.Fatal(err)
		}
		var rec struct {
			DesignReferences []review.DesignReference `json:"design_references"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatal(err)
		}
		deepEq(t, "recorded design_references", rec.DesignReferences, []review.DesignReference{{
			File:            refFile,
			ReferenceSHA256: refSHA,
			CaptureSHA256:   capSHA,
			CaptureTree:     in.Evidence.Pass.Tree,
			Same:            "no",
			Differences:     []string{"Button spacing is tighter."},
		}})
	})

	t.Run("Images false without block approves unchanged", func(t *testing.T) {
		t.Parallel()
		in, h := newReview(t)
		desc := externalDescriptor()
		desc.RoleCapabilities = map[string]executor.RoleCapabilities{
			executor.RoleReview: {Images: false},
		}
		x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(`{"verdict":"approve","findings":[]}`)}}
		res, err := review.NewExternal(x, desc, 4).Review(context.Background(), in, h)
		if err != nil {
			t.Fatal(err)
		}
		eq(t, "verdict", res.Record.Verdict, "approve")
		raw, err := os.ReadFile(filepath.Join(h.dir, review.File(1)))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "design_references") {
			t.Errorf("review record without block unexpectedly contains design_references: %s", raw)
		}
	})
}
