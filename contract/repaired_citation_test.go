package contract

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// citingScenario is a submit_review approval whose one requirement cites the acceptance ref.
func citingScenario(ref string) string {
	return `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"acceptance","ref":"` + ref + `","met":true}]}`
}

const blockedVerdict = `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 is not met"}],"requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`

// scenarioPass is pass n of tree in which S has the status and T passed; both share a step.
func scenarioPass(n int, tree, status string) verify.Pass {
	steps := []verify.StepRecord{{Keyword: "Given ", Text: "a shared step"}}
	return verify.Pass{N: n, Clean: true, Green: status == "passed", Tree: tree, Acceptance: &verify.Acceptance{
		Scenarios: []verify.ScenarioResult{{Name: "S", Status: status, Steps: steps}, {Name: "T", Status: "passed", Steps: steps}},
	}}
}

// repairRound is one external round: it first writes edit to app.txt, when set, then submits.
type repairRound struct{ edit, verdict string }

// repairExternal runs an external review of a candidate whose pass has S passed.
func repairExternal(t *testing.T, in review.Input, h *fakeEnv, rounds ...repairRound) (review.Result, []executor.Input, error) {
	t.Helper()
	in.Evidence.Pass = scenarioPass(1, greenTree, "passed")
	x := &fakeExecutor{t: t}
	for _, r := range rounds {
		x.results = append(x.results, structured(r.verdict))
	}
	next := 0
	in.Tools.Round = func(ctx context.Context, sess executor.Session, input executor.Input) (executor.RoundResult, error) {
		if next < len(rounds) && rounds[next].edit != "" {
			writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), rounds[next].edit)
		}
		next++
		return sess.Round(ctx, input)
	}
	res, err := review.NewExternal(x, externalDescriptor(), 8).Review(context.Background(), in, h)
	return res, x.inputs, err
}

// assertNoRefusal fails when a message to the reviewer refuses a verdict.
func assertNoRefusal(t *testing.T, h *fakeEnv, inputs []executor.Input) {
	t.Helper()
	for _, input := range inputs {
		if strings.HasPrefix(input.Feedback, "Not a valid verdict") {
			t.Errorf("message to the reviewer: got %q, want no refusal", input.Feedback)
		}
	}
	eq(t, "refused verdicts", len(eventsNamed(t, h, "review_allowance")), 0)
}

func assertContains(t *testing.T, what, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("%s: got %q, want it to contain %q", what, got, want)
	}
}

func TestExternalRepairCitingAnOlderResultIsVerifiedFirst(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.verifies = []verify.Pass{scenarioPass(2, otherTree, "passed")}
	res, inputs, err := repairExternal(t, in, h, repairRound{otherText, citingScenario("S")}, repairRound{"", citingScenario("S")})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "rounds", len(inputs), 2)
	eq(t, "verifications left", len(h.verifies), 0)
	eq(t, "verdict", res.Record.Verdict, "approve")
	eq(t, "approved tree", res.Record.Tree, otherTree)
	assertNoRefusal(t, h, inputs)
}

func TestExternalRedVerificationThenContradictsTheCitation(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.verifies = []verify.Pass{scenarioPass(2, otherTree, "failed")}
	_, inputs, err := repairExternal(t, in, h,
		repairRound{otherText, citingScenario("S")}, repairRound{"", citingScenario("S")}, repairRound{"", blockedVerdict})
	wantError(t, "blocked", err, "candidate", "review_blocked")
	eq(t, "rounds", len(inputs), 3)
	eq(t, "verifications left", len(h.verifies), 0)
	for _, want := range []string{"Final verification of your repairs failed", "fixture feedback of pass 2"} {
		assertContains(t, "second message", inputs[1].Feedback, want)
	}
	if strings.Contains(inputs[1].Feedback, "whose result is of tree") {
		t.Errorf("second message: got %q, want no refusal of the older result", inputs[1].Feedback)
	}
	assertContains(t, "third message", inputs[2].Feedback, `cites acceptance scenario "S", which failed on the current tree`)
}

func TestExternalSecondRepairIsVerifiedAfterAFailedScenario(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	const third = "candidate, repaired a second time\n"
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), third)
	thirdTree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), "candidate\n")
	h.verifies = []verify.Pass{scenarioPass(2, otherTree, "failed"), scenarioPass(3, thirdTree, "passed")}
	res, inputs, err := repairExternal(t, in, h,
		repairRound{otherText, citingScenario("S")}, repairRound{third, citingScenario("S")}, repairRound{"", citingScenario("S")})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "rounds", len(inputs), 3)
	eq(t, "verifications left", len(h.verifies), 0)
	eq(t, "verdict", res.Record.Verdict, "approve")
	eq(t, "approved tree", res.Record.Tree, thirdTree)
	assertNoRefusal(t, h, inputs)
}

// Verify is not scripted: fakeEnv fails the test when the review verifies anything.
func TestExternalRepairCitingNoScenarioIsRefusedBeforeVerification(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	_, inputs, err := repairExternal(t, in, h,
		repairRound{otherText, citingScenario("no such name")}, repairRound{"", citingScenario("a shared step")}, repairRound{"", blockedVerdict})
	wantError(t, "blocked", err, "candidate", "review_blocked")
	eq(t, "rounds", len(inputs), 3)
	assertContains(t, "second message", inputs[1].Feedback, "names no scenario of the acceptance result")
	assertContains(t, "third message", inputs[2].Feedback, "which is ambiguous")
}

// citingCheck is a submit_review approval whose one requirement cites the check ref.
func citingCheck(ref string) string {
	return `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"check","ref":"` + ref + `","met":true}]}`
}

// checkPass is pass n of tree with configured checks "vet" (passed) and "go-test" (with status).
func checkPass(n int, tree string, goTestStatus int) verify.Pass {
	var failing []string
	if goTestStatus != 0 {
		failing = []string{"check:go-test"}
	}
	return verify.Pass{
		N:     n,
		Clean: true,
		Green: goTestStatus == 0,
		Tree:  tree,
		Checks: []verify.CommandResult{
			{Name: "vet", Command: "go vet ./...", Status: 0},
			{Name: "go-test", Command: "go test ./...", Status: goTestStatus},
		},
		Failing: failing,
	}
}

// repairExternalChecks runs an external review of a candidate whose pass has configured checks passed.
func repairExternalChecks(t *testing.T, in review.Input, h *fakeEnv, rounds ...repairRound) (review.Result, []executor.Input, error) {
	t.Helper()
	in.Evidence.Pass = checkPass(1, greenTree, 0)
	x := &fakeExecutor{t: t}
	for _, r := range rounds {
		x.results = append(x.results, structured(r.verdict))
	}
	next := 0
	in.Tools.Round = func(ctx context.Context, sess executor.Session, input executor.Input) (executor.RoundResult, error) {
		if next < len(rounds) && rounds[next].edit != "" {
			writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), rounds[next].edit)
		}
		next++
		return sess.Round(ctx, input)
	}
	res, err := review.NewExternal(x, externalDescriptor(), 8).Review(context.Background(), in, h)
	return res, x.inputs, err
}

func TestExternalRepairCitingPassedCheckIsVerifiedFirst(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	verified := checkPass(2, otherTree, 0)
	h.verifies = []verify.Pass{verified}
	res, inputs, err := repairExternalChecks(t, in, h, repairRound{otherText, citingCheck("go-test")}, repairRound{"", citingCheck("go-test")})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "rounds", len(inputs), 2)
	eq(t, "verifications left", len(h.verifies), 0)
	eq(t, "verdict", res.Record.Verdict, "approve")
	eq(t, "approved tree", res.Record.Tree, otherTree)
	assertNoRefusal(t, h, inputs)
	assertContains(t, "second message", inputs[1].Feedback, "# Check results of the final pass\n\n"+verified.Results())
	assertContains(t, "second message", inputs[1].Feedback, repairListedHeader)
}

func TestExternalRedCheckThenContradictsCitation(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.verifies = []verify.Pass{checkPass(2, otherTree, 1)}
	_, inputs, err := repairExternalChecks(t, in, h,
		repairRound{otherText, citingCheck("go-test")}, repairRound{"", citingCheck("go-test")}, repairRound{"", blockedVerdict})
	wantError(t, "blocked", err, "candidate", "review_blocked")
	eq(t, "rounds", len(inputs), 3)
	eq(t, "verifications left", len(h.verifies), 0)
	for _, want := range []string{"Final verification of your repairs failed", "fixture feedback of pass 2"} {
		assertContains(t, "second message", inputs[1].Feedback, want)
	}
	if strings.Contains(inputs[1].Feedback, "whose result is of tree") {
		t.Errorf("second message: got %q, want no refusal of the older result", inputs[1].Feedback)
	}
	assertContains(t, "third message", inputs[2].Feedback, `cites check "go-test", which failed on the current tree`)
}

// Verify is not scripted: fakeEnv fails the test when the review verifies anything.
func TestExternalRepairCitingUnknownCheckIsRefusedBeforeVerification(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	_, inputs, err := repairExternalChecks(t, in, h,
		repairRound{otherText, citingCheck("no-such-check")}, repairRound{"", blockedVerdict})
	wantError(t, "blocked", err, "candidate", "review_blocked")
	eq(t, "rounds", len(inputs), 2)
	assertContains(t, "second message", inputs[1].Feedback, "Not a valid verdict:")
	assertContains(t, "second message", inputs[1].Feedback, "vet")
	assertContains(t, "second message", inputs[1].Feedback, "go-test")
}
