package contract

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// stages are the stages a review recorded, consecutive repeats merged.
func stages(h *fakeEnv) []string {
	var out []string
	for _, s := range h.stages {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// TestIndependentReviewApprovesTheGreenPass pins the native review kogen-build runs by default
// (review.Independent{} through its delegate): the review of the number it is given, one
// request of the review model with the reviewer's instructions and tools, the checkpoints of the
// review stages, the review record review-1.json, the run log's review event, the progress lines
// and the approval of the very pass under review (items independent-approve, review-record;
// kogen-build build/review_test.go and the state golden review-approve).
func TestIndependentReviewApprovesTheGreenPass(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"fine"}]}`)}
	pass := greenPass()
	ap, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "independent-approve pass", ap.Pass, pass)
	eq(t, "independent-approve record verdict", ap.Record.Verdict, "approve")
	eq(t, "independent-approve record n", ap.Record.N, 1)
	eq(t, "independent-approve record tree", ap.Record.Tree, greenTree)
	eq(t, "independent-approve repairs", ap.Repairs, 0)
	acct := ap.Account
	if acct == nil {
		t.Fatal("review-account: the approval has no Account")
	}
	eq(t, "review-account requests", acct.Review.Requests, 1)
	deepEq(t, "review-account tokens", []*int{acct.Review.Input, acct.Review.Cached, acct.Review.Output}, []*int{core.Count(10), core.Count(0), core.Count(2)})
	eq(t, "review-account repair rounds", acct.RepairRounds, 0)
	eq(t, "review-account first tree", acct.Effect.FirstTree, greenTree)
	eq(t, "review-account final tree", acct.Effect.FinalTree, greenTree)
	eq(t, "review-account tree changed", *acct.Effect.TreeChanged, false)
	deepEq(t, "review-account lines", []int{*acct.Effect.FilesChanged, *acct.Effect.LinesAdded, *acct.Effect.LinesDeleted}, []int{0, 0, 0})
	eq(t, "review-account blockers", acct.Effect.Blockers, 0)
	deepEq(t, "review-account defects", acct.Effect.Defects, []string{})
	eq(t, "review-account first tree green", acct.Effect.FirstTreeGreen, true)
	// Input.Attempt is zero here: the attempt's counts and token totals are the review's or unknown.
	deepEq(t, "review-account attempt", acct.Attempt, review.Spend{Requests: 1, WallMS: acct.Review.WallMS})
	deepEq(t, "independent-approve last review", *h.last, ap.Record)

	eq(t, "independent-approve requests", len(h.requests), 1)
	sp := h.requests[0]
	deepEq(t, "independent-approve role", sp.Role, reviewRole)
	eq(t, "independent-approve instructions", sp.Instructions, review.ReviewerInstructions())
	var names []string
	for _, d := range sp.Tools {
		if m, ok := d.(map[string]any); ok {
			names = append(names, m["name"].(string))
		}
	}
	if !slices.Contains(names, review.SubmitReviewTool) {
		t.Errorf("independent-approve tools: %v has no %s", names, review.SubmitReviewTool)
	}
	deepEq(t, "independent-approve stages", stages(h), []string{route.StageReview, "tool", route.StageReviewVerify})
	deepEq(t, "independent-approve progress", h.progress, []string{"kogen: reviewing (review 1)", "kogen: review 1: approve, 0 blocking"})
	eq(t, "independent-approve material event", h.materials, 1)

	rec := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))
	for _, key := range []string{"model", "effort", "usage", "verdict", "findings", "tree", "attempts"} {
		if _, ok := rec[key]; !ok {
			t.Errorf("review-record: review-1.json has no %q: %v", key, rec)
		}
	}
	eq(t, "review-record model", rec["model"], any(reviewRole.Model))
	eq(t, "review-record effort", rec["effort"], any(reviewRole.Effort))
	eq(t, "review-record verdict", rec["verdict"], any("approve"))
	eq(t, "review-record tree", rec["tree"], any(greenTree))
	ev := eventsNamed(t, h, "review")
	eq(t, "independent-approve review events", len(ev), 1)
	eq(t, "independent-approve review event verdict", ev[0]["verdict"], any("approve"))
	eq(t, "independent-approve review event pass", ev[0]["pass"], any(1))
}

// TestIndependentReviewChangesIsTheReviewBlockedStop pins that a changes verdict ends the Build
// with candidate/review_blocked naming each blocking finding, and leaves the verdict in a
// review_verify checkpoint (item independent-blocked; kogen-build build/review_test.go and the
// state golden review-changes).
func TestIndependentReviewChangesIsTheReviewBlockedStop(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{submitReview(`{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"The required correction is in app.txt, which is protected by the approved baseline."}],"cannot_repair":"The required correction is in app.txt, which is protected by the approved baseline."}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	e := wantError(t, "independent-blocked", err, "candidate", "review_blocked")
	eq(t, "independent-blocked exit", e.Exit, 1)
	deepEq(t, "independent-blocked lines", e.Lines, []string{"review: app.txt:1: The required correction is in app.txt, which is protected by the approved baseline."})
	eq(t, "independent-blocked last review", h.last.Verdict, "changes")
	eq(t, "independent-blocked result verdict", res.Record.Verdict, "changes")
	eq(t, "independent-blocked result findings", len(res.Record.Findings), 1)
	last := h.saves[len(h.saves)-1]
	eq(t, "independent-blocked stage", last.Stage, route.StageReviewVerify)
	s, err := review.DecodeSession(last.Session)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "independent-blocked session verdict", s.Verdict.Verdict, "changes")
	eq(t, "independent-blocked session tree", s.Tree, greenTree)
	deepEq(t, "review-account session blockers", s.Blockers, []string{"app.txt:1: The required correction is in app.txt, which is protected by the approved baseline."})
	acct := res.Account
	if acct == nil {
		t.Fatal("review-account: the blocked review has no Account")
	}
	eq(t, "review-account blocked requests", acct.Review.Requests, 1)
	eq(t, "review-account blockers", acct.Effect.Blockers, 1)
	deepEq(t, "review-account defects", acct.Effect.Defects, []string{"app.txt:1: The required correction is in app.txt, which is protected by the approved baseline."})
	eq(t, "review-account first tree green", acct.Effect.FirstTreeGreen, false)
}

// TestIndependentReviewWithoutAVerdictIsHandedToTheBuild pins the end of a review without a
// valid verdict: a prose-only turn is reminded once, the second ends the review, the Result
// carries its Invalid and the stop is review.InvalidError (item independent-invalid; kogen-build
// build/k_reviewretry_test.go and review_retry.go, which record review.InvalidRecord).
func TestIndependentReviewWithoutAVerdictIsHandedToTheBuild(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{prose("looks fine"), prose("still fine")}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	wantError(t, "independent-invalid", err, "candidate", "review_invalid")
	eq(t, "independent-invalid requests", len(h.requests), 2)
	eq(t, "independent-invalid reminder forces submit_review", h.requests[1].ForceTool, review.SubmitReviewTool)
	if res.Invalid == nil {
		t.Fatal("independent-invalid: the review's Invalid is missing")
	}
	eq(t, "independent-invalid review", res.Invalid.Review, 1)
	eq(t, "independent-invalid reason", res.Invalid.Reason, "no_tool_reminder_exhausted")
	eq(t, "independent-invalid no-tool reminders", res.Invalid.NoToolReminder, 1)
	eq(t, "independent-invalid pass", res.Invalid.Pass.Tree, greenTree)
	eq(t, "independent-invalid prose turns", res.Invalid.ProseTurns, 2)
	eq(t, "independent-invalid forced requests", res.Invalid.ForcedRequests, 1)
	eq(t, "independent-invalid forced answered", res.Invalid.ForcedAnswered, 0)
	eq(t, "independent-invalid route", res.Invalid.Route, "chatgpt")
	eq(t, "independent-invalid model", res.Invalid.Model, "fixture-review-model")
	eq(t, "independent-invalid tool choice", res.Invalid.ToolChoice, "api_forced")
	deepEq(t, "independent-invalid record", review.InvalidRecord(1), core.ReviewRecord{N: 1, Verdict: "invalid", Findings: []map[string]any{}})
}

// TestIndependentResumeJudgesTheSavedVerdict pins Resume of a review_verify checkpoint: the
// saved approval is judged again on the current tree without a new request, and a checkpoint
// whose review state cannot be read is refused (item independent-resume; kogen-build
// build/resume_test.go and the state golden resumed).
func TestIndependentResumeJudgesTheSavedVerdict(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	pass := greenPass()
	raw, err := review.Session{Role: reviewRole, Usage: core.ZeroTokens(), Seen: greenTree, Tree: greenTree,
		Verdict: &review.Verdict{Verdict: "approve"}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
	ap, err := review.Independent{}.Resume(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "independent-resume requests", len(h.requests), 0)
	eq(t, "independent-resume verdict", ap.Record.Verdict, "approve")
	eq(t, "independent-resume review number", ap.Record.N, 1)
	deepEq(t, "independent-resume pass", ap.Pass, pass)

	in2, h2 := newReview(t)
	in2.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Session: []byte(`{"attempts":"no"}`)}
	refused, err := review.Independent{}.Resume(context.Background(), in2, h2)
	wantError(t, "independent-resume refused", err, "candidate", "resume_refused")
	if refused.Account != nil {
		t.Errorf("review-account: a refused resume has an Account: %+v", refused.Account)
	}
}

// TestIndependentApprovalOfAnUnverifiedTreeIsVerifiedFirst pins the exact-tree rule: an approval
// of a tree that is not the green pass's is verified by the caller (Env.Verify); the changed
// contents, which the reviewer was not given, go back to the same reviewer with their diff, and
// only its approval of the verified tree binds (item independent-exact-tree; kogen-build
// build/review_test.go).
func TestIndependentApprovalOfAnUnverifiedTreeIsVerifiedFirst(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText) // the candidate changed after the green pass
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`), submitReview(`{"verdict":"approve","findings":[]}`)}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	ap, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "independent-exact-tree verified", len(h.verifies), 0)
	eq(t, "independent-exact-tree requests", len(h.requests), 2)
	eq(t, "independent-exact-tree repairs", h.repairs, 1)
	eq(t, "independent-exact-tree result repairs", ap.Repairs, 1)
	eq(t, "independent-exact-tree pass", ap.Pass.N, 2)
	eq(t, "independent-exact-tree tree", ap.Record.Tree, otherTree)
	sent := h.requests[1].Input
	last, _ := sent[len(sent)-1].(map[string]any)
	content, _ := last["content"].(string)
	if !strings.HasPrefix(content, "Your verdict was not applied: the candidate changed after its contents were delivered to you, other than through your own Kogen tool calls: app.txt.\n") ||
		!strings.Contains(content, "diff --git a/app.txt b/app.txt") || !strings.Contains(content, "-candidate\n+"+otherText) {
		t.Errorf("independent-exact-tree feedback: %q", content)
	}
	if !slices.Contains(h.progress, "kogen: review 1: the candidate changed after its contents were delivered (app.txt); returning the changes to the reviewer") {
		t.Errorf("independent-exact-tree progress: %q", h.progress)
	}
}

// TestIndependentRepairRoundCarriesTheReminderCount pins that a repair round keeps the
// reminders and counters of the review (item independent-prose-carry): a prose-only turn after
// the repair feedback is reminded while under the cap, and the cap counts the reminders of the
// earlier conversation, so the third prose-only turn after the repair ends the review.
func TestIndependentRepairRoundCarriesTheReminderCount(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
	h.answers = []*provider.Response{
		prose("fine"), // reminder 1
		submitReview(`{"verdict":"approve","findings":[]}`), // an unverified tree: a repair round
		prose("fine"), // reminder 2
		readFile("app.txt"),
		prose("fine"), // reminder 3
		readFile("app.txt"),
		prose("fine"), // the cap
		submitReview(`{"verdict":"approve","findings":[]}`),
	}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	wantError(t, "independent-prose-carry", err, "candidate", "review_invalid")
	eq(t, "independent-prose-carry requests", len(h.requests), 7)
	eq(t, "independent-prose-carry reminder forces submit_review", h.requests[3].ForceTool, review.SubmitReviewTool)
	if res.Invalid == nil {
		t.Fatal("independent-prose-carry: the review's Invalid is missing")
	}
	eq(t, "independent-prose-carry reason", res.Invalid.Reason, "no_tool_reminder_cap")
	eq(t, "independent-prose-carry reminders", res.Invalid.NoToolReminder, 3)
	eq(t, "independent-prose-carry prose turns", res.Invalid.ProseTurns, 4)
	eq(t, "independent-prose-carry forced requests", res.Invalid.ForcedRequests, 3)
	eq(t, "independent-prose-carry forced answered", res.Invalid.ForcedAnswered, 3)
	eq(t, "independent-prose-carry repaired", res.Invalid.Repaired, true)
}

// shellCall is a model answer calling shell with command.
func shellCall(command string) *provider.Response {
	return &provider.Response{Items: []map[string]any{{
		"type": "function_call", "call_id": "call-shell", "name": "shell", "arguments": `{"command":"` + command + `"}`,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}
}

// TestIndependentReviewRecordsItsProbesAndRequirements pins that the native review records the
// command of each shell call in Session.Probes, keeps it in the checkpoint and carries it through
// a repair round, that a probe it ran may be cited, and that review-1.json keeps the
// requirements, [] when the submission had none, together with the exit status and tree of each
// call in Session.ProbeRuns (items session-probes, session-probe-runs, review-requirements).
func TestIndependentReviewRecordsItsProbesAndRequirements(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	const empty = `{"verdict":"approve","findings":[]}`
	h.answers = []*provider.Response{submitReview(empty)}
	if _, err := (review.Independent{}).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "empty probe history", len(s.Probes)+len(s.ProbeRuns), 0)
	rec := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))
	deepEq(t, "review-requirements empty", rec["requirements"], any([]any{}))
	if _, found := rec["probe_runs"]; found {
		t.Error("the review record added probe history without a run")
	}

	// Repair feedback carries the ordered observations without replaying either one.
	in, h = newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
	const cited = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"probe-3","met":true}]}`
	const failed = "cat app.txt; exit 7"
	h.answers = []*provider.Response{shellCall(failed), shellCall("cat app.txt"), shellCall("cat app.txt"), submitReview(cited), submitReview(cited)}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	ap, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "session-probes repaired requests", len(h.requests), 5)
	eq(t, "session-probes repaired record", ap.Record.Verdict, "approve")
	eq(t, "failed result metadata", lastOutput(h.requests[1]), "exit status: 7\nprobe ref: probe-1\n\n"+otherText)
	eq(t, "first successful result metadata", lastOutput(h.requests[2]), "exit status: 0\nprobe ref: probe-2\n\n"+otherText)
	eq(t, "repeated result metadata", lastOutput(h.requests[3]), "exit status: 0\nprobe ref: probe-3\n\n"+otherText)
	zero, seven := 0, 7
	want := []review.ProbeRun{
		{Ref: "probe-1", Command: failed, Status: &seven, Tree: otherTree},
		{Ref: "probe-2", Command: "cat app.txt", Status: &zero, Tree: otherTree},
		{Ref: "probe-3", Command: "cat app.txt", Status: &zero, Tree: otherTree},
	}
	var saved *review.Checkpoint
	for _, c := range h.saves {
		s, err := review.DecodeSession(c.Session)
		if err == nil && c.Stage == route.StageReview && s.Repaired && len(s.Listed) == 1 {
			deepEq(t, "session-probes checkpoint commands", s.Probes, []string{failed, "cat app.txt", "cat app.txt"})
			deepEq(t, "session-probe-runs checkpoint", s.ProbeRuns, want)
			if s.Requests < 4 {
				t.Errorf("repair feedback lost request count: %d", s.Requests)
			}
			saved = &c
		}
	}
	if saved == nil {
		t.Fatal("session-probes: no checkpoint after the repair round kept the probes")
	}
	checkRecord := func(refs ...string) {
		t.Helper()
		var record struct {
			Requirements []review.Requirement `json:"requirements"`
			ProbeRuns    []review.ProbeRun    `json:"probe_runs"`
		}
		raw, err := os.ReadFile(filepath.Join(in.Run.Dir, review.File(1)))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatal(err)
		}
		deepEq(t, "saved run history", record.ProbeRuns, want)
		var requirements []review.Requirement
		for i, ref := range refs {
			requirements = append(requirements, review.Requirement{Requirement: fmt.Sprintf("R%d", i+1), Evidence: "probe", Ref: ref, Met: true})
		}
		deepEq(t, "saved requirements", record.Requirements, requirements)
	}
	checkRecord("probe-3")

	// Resume from that checkpoint, keep the old citation, and append a new run.
	in.Checkpoint = saved
	h.answers = []*provider.Response{shellCall("cat ./app.txt"), submitReview(`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"probe-3","met":true},{"requirement":"R2","evidence":"probe","ref":"probe-4","met":true}]}`)}
	resumed, err := review.Independent{}.Resume(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "resumed approved tree", resumed.Record.Tree, otherTree)
	eq(t, "resumed requests", len(h.requests), 7)
	eq(t, "resumed probe metadata", lastOutput(h.requests[6]), "exit status: 0\nprobe ref: probe-4\n\n"+otherText)
	want = append(want, review.ProbeRun{Ref: "probe-4", Command: "cat ./app.txt", Status: &zero, Tree: otherTree})
	checkRecord("probe-3", "probe-4")
}

// lastOutput is the text of the last item of a request's input: the tool result it ends with.
func lastOutput(r review.Request) string {
	m, _ := r.Input[len(r.Input)-1].(map[string]any)
	out, _ := m["output"].(string)
	return out
}

// TestIndependentReviewJudgesACitedProbeByItsLatestRun pins that a probe cited after the tree
// changed since its latest run is refused with both trees, that running it again on the current
// tree establishes the requirement, and that only an accepted submission's requirements bind a
// later approval (items validate-evidence, session-listed).
func TestIndependentReviewJudgesACitedProbeByItsLatestRun(t *testing.T) {
	t.Parallel()
	const cited = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"cat app.txt","met":true}]}`
	in, h := newReview(t)
	edit := shellCall("printf '%s\\n' 'candidate, edited after the green pass' > app.txt")
	h.answers = []*provider.Response{shellCall("cat app.txt"), edit, submitReview(cited), shellCall("cat app.txt"), submitReview(cited)}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "validate-evidence older tree requests", len(h.requests), 5)
	eq(t, "validate-evidence older tree refusal", lastOutput(h.requests[3]), `invalid verdict:
requirement "R1" cites probe "cat app.txt", whose latest run in this review was on tree `+greenTree+`, not on the current tree `+otherTree+`: run it again on the current tree before citing it`)
	eq(t, "validate-evidence older tree verdict", res.Record.Verdict, "approve")

	// A refused submission lists nothing: a later approval may omit its requirements or list
	// others, and the checkpoint lists only what the accepted submissions listed.
	for name, c := range map[string]struct {
		second string
		listed []string
	}{
		"absent":    {`{"verdict":"approve","findings":[]}`, nil},
		"missing":   {`{"verdict":"approve","findings":[],"requirements":[{"requirement":"R2","evidence":"test","ref":"t","met":true}]}`, []string{"R2"}},
		"respelled": {`{"verdict":"approve","findings":[],"requirements":[{"requirement":"r1","evidence":"test","ref":"t","met":true}]}`, []string{"r1"}},
	} {
		in, h := newReview(t)
		h.answers = []*provider.Response{submitReview(cited), submitReview(c.second)}
		res, err := review.Independent{}.Review(context.Background(), in, h)
		if err != nil {
			t.Fatalf("session-listed refused %s: %v", name, err)
		}
		eq(t, "session-listed refused "+name+" verdict", res.Record.Verdict, "approve")
		eq(t, "session-listed refused "+name+" refusal", lastOutput(h.requests[1]), "invalid verdict:\nrequirement \"R1\" cites a probe that did not run in this review: run its command with shell before citing it")
		s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
		if err != nil {
			t.Fatal(err)
		}
		deepEq(t, "session-listed refused "+name+" checkpoint", s.Listed, c.listed)
	}

	// An accepted submission's requirements stay binding even when the review sends it back for
	// another round: an approval that drops one is refused naming it, and the fourth consecutive
	// refusal ends the review.
	const dropped = `requirement "R1" was listed by an earlier submission of this review and is missing: keep every requirement in requirements, with evidence observed on the current tree`
	const accepted = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true}]}`
	for name, second := range map[string]string{
		"absent":  `{"verdict":"approve","findings":[]}`,
		"missing": `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R2","evidence":"test","ref":"t","met":true}]}`,
	} {
		in, h := newReview(t)
		writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
		h.answers = []*provider.Response{submitReview(accepted), submitReview(second), submitReview(second), submitReview(second), submitReview(second)}
		h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
		res, err := review.Independent{}.Review(context.Background(), in, h)
		wantError(t, "session-listed accepted "+name, err, "candidate", "review_invalid")
		eq(t, "session-listed accepted "+name+" refusal", lastOutput(h.requests[2]), "invalid verdict:\n"+dropped)
		if res.Invalid == nil || !slices.Equal(res.Invalid.Problems, []string{dropped}) {
			t.Errorf("session-listed accepted %s: the missing requirement was not the only problem: %+v", name, res.Invalid)
		}
		s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
		if err != nil {
			t.Fatal(err)
		}
		deepEq(t, "session-listed accepted "+name+" checkpoint", s.Listed, []string{"R1"})
	}

	// A later approval that respells an accepted requirement is accepted, and the first accepted
	// spelling stays the one listed and recorded.
	in, h = newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
	respelled := `{"verdict":"approve","findings":[],"requirements":[{"requirement":"  r1 ","evidence":"test","ref":"t","met":true}]}`
	h.answers = []*provider.Response{submitReview(accepted), submitReview(respelled)}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	res, err = review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "session-listed respelled verdict", res.Record.Verdict, "approve")
	rec := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))
	deepEq(t, "session-listed respelled record", rec["requirements"], any([]any{map[string]any{"requirement": "R1", "evidence": "test", "ref": "t", "met": true}}))
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "session-listed respelled checkpoint", s.Listed, []string{"R1"})
}

func TestThirdRequestSequence(t *testing.T) {
	in, h := newReview(t)
	h.answers = []*provider.Response{shellCall("echo one"), shellCall("echo two"), submitReview(`{"verdict":"approve","findings":[]}`)}
	if _, err := (review.Independent{}).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	if len(h.requests) != 3 {
		t.Fatalf("requests: %d", len(h.requests))
	}
	initial := h.requests[0].Input
	if len(initial) != 1 {
		t.Fatalf("initial input: %d items", len(initial))
	}
	expected := slices.Clone(initial)
	for i, r := range h.requests {
		deepEq(t, "role", r.Role, reviewRole)
		eq(t, "instructions", r.Instructions, review.ReviewerInstructions())
		deepEq(t, "tools", r.Tools, h.requests[0].Tools)
		eq(t, "force", r.ForceTool, "")
		deepEq(t, "input", r.Input, expected)
		if i < 2 {
			word := []string{"one", "two"}[i]
			expected = slices.Concat(expected, []any{
				map[string]any{"type": "function_call", "call_id": "call-shell", "name": "shell", "arguments": `{"command":"echo ` + word + `"}`},
				map[string]any{"type": "function_call_output", "call_id": "call-shell", "output": fmt.Sprintf("exit status: 0\nprobe ref: probe-%d\n\n%s\n", i+1, word)},
			})
		}
	}
}

// TestAccountSessionSurvivesTheRetryAndRepairReconstructions pins that the session's blockers
// and wall_ms travel through the session a retry reopens and the one a repair round rebuilds,
// that a resume adds its own elapsed time to the checkpoint's, and that a blocker raised before
// the resume is counted once in the account (items account-session, review-account).
func TestAccountSessionSurvivesTheRetryAndRepairReconstructions(t *testing.T) {
	t.Parallel()
	defect := "app.txt:1: m"
	blocked := review.Verdict{Verdict: "changes", Findings: []map[string]any{{"path": "app.txt", "line": 1, "severity": "blocking", "message": "m"}}}
	pass := greenPass()

	// The retry of a blocked review.
	in, h := newReview(t)
	raw, err := review.Session{Role: reviewRole, Usage: core.ZeroTokens(), Input: []any{map[string]any{"role": "user", "content": "prior"}},
		Seen: greenTree, Tree: greenTree, Verdict: &blocked, Requests: 2, Blockers: []string{defect}, WallMS: 500}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
	h.verifies = []verify.Pass{{N: 2, Tree: greenTree, Green: true}}
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
	res, err := review.Independent{}.Resume(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	for i, save := range h.saves {
		s, err := review.DecodeSession(save.Session)
		if err != nil {
			t.Fatal(err)
		}
		deepEq(t, fmt.Sprintf("account-session retry save %d blockers", i), s.Blockers, []string{defect})
		if s.WallMS < 500 {
			t.Errorf("account-session retry save %d: wall_ms %d, want at least the checkpoint's 500", i, s.WallMS)
		}
	}
	acct := res.Account
	if acct == nil {
		t.Fatal("review-account: the resumed review has no Account")
	}
	deepEq(t, "review-account resumed defects", acct.Effect.Defects, []string{defect})
	eq(t, "review-account resumed blockers", acct.Effect.Blockers, 1)
	eq(t, "review-account resumed requests", acct.Review.Requests, 3)
	eq(t, "review-account resumed first tree green", acct.Effect.FirstTreeGreen, false)
	if acct.Review.WallMS < 500 {
		t.Errorf("review-account resumed wall: %d ms, want at least the checkpoint's 500", acct.Review.WallMS)
	}

	// A repair round: the approval of a tree the reviewer was not given.
	in, h = newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
	raw, err = review.Session{Role: reviewRole, Usage: core.ZeroTokens(), Seen: greenTree, Blockers: []string{defect}, WallMS: 500}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Session: raw}
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`), submitReview(`{"verdict":"approve","findings":[]}`)}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	res, err = review.Independent{}.Resume(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	last := h.saves[len(h.saves)-1]
	s, err := review.DecodeSession(last.Session)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "account-session repair blockers", s.Blockers, []string{defect})
	if s.WallMS < 500 {
		t.Errorf("account-session repair: wall_ms %d, want at least the checkpoint's 500", s.WallMS)
	}
	eq(t, "review-account repair rounds", res.Account.RepairRounds, 1)
	eq(t, "review-account repair tree changed", *res.Account.Effect.TreeChanged, true)
	eq(t, "review-account repair final tree", res.Account.Effect.FinalTree, otherTree)
	deepEq(t, "review-account repair lines", []int{*res.Account.Effect.FilesChanged, *res.Account.Effect.LinesAdded, *res.Account.Effect.LinesDeleted}, []int{1, 1, 1})
}

// readsEnv is a fake Env whose Unread reports part "a" until a read_file output of app.txt (it
// contains "candidate") is in the conversation it is given.
type readsEnv struct{ *fakeEnv }

func (h *readsEnv) Unread(input []any) ([]string, error) {
	for _, item := range input {
		m, _ := item.(map[string]any)
		if out, _ := m["output"].(string); m["type"] == "function_call_output" && strings.Contains(out, "candidate") {
			return nil, nil
		}
	}
	return []string{"a"}, nil
}

// batch is one model answer with several tool calls, call i having the id "call-<i>".
func batch(calls ...[2]string) *provider.Response {
	var items []map[string]any
	for i, c := range calls {
		items = append(items, map[string]any{
			"type": "function_call", "call_id": "call-" + itoa(i+1), "name": c[0], "arguments": c[1],
		})
	}
	return &provider.Response{Items: items, Usage: provider.Usage{Input: 10, Output: 2}}
}

// outputsOf are the outputs of the tool calls "call-1", "call-2", ... a request's input answers.
func outputsOf(r review.Request) []string {
	var outs []string
	for _, item := range r.Input {
		m, _ := item.(map[string]any)
		if m["type"] == "function_call_output" {
			out, _ := m["output"].(string)
			outs = append(outs, out)
		}
	}
	return outs
}

// TestCallsAfterASubmissionAreAnsweredByItsOutcome pins how the calls that follow a submit_review
// call in the same response are answered (item submit-then-calls): after a refused submission the
// read-only calls run and their outputs follow the refusal, any other call is answered "not run"
// and does nothing, the refusal is accounted once and the reads count as progress on unread parts
// in the next turn; after an accepted verdict every later call is ignored.
func TestCallsAfterASubmissionAreAnsweredByItsOutcome(t *testing.T) {
	t.Parallel()
	const approve = `{"verdict":"approve","findings":[]}`
	const notRun = "not run: the submission was refused; make this call again in the next response"
	const unreadRefusal = "invalid verdict:\nRead all pinned source evidence before approving: 1 unread part(s); use read_file on a"

	in, base := newReview(t)
	h := &readsEnv{base}
	base.answers = []*provider.Response{
		batch(
			[2]string{"submit_review", approve},
			[2]string{"read_file", `{"path":"app.txt"}`},
			[2]string{"list_files", `{}`},
			[2]string{"write_file", `{"path":"app.txt","content":"x\n"}`},
			[2]string{"shell", `{"command":"echo x"}`},
			[2]string{"submit_review", approve},
			[2]string{"no_such_tool", `{}`},
		),
		submitReview(approve),
	}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "submit-then-calls requests", len(base.requests), 2)
	eq(t, "submit-then-calls verdict", res.Record.Verdict, "approve")
	deepEq(t, "submit-then-calls outputs", outputsOf(base.requests[1]), []string{
		unreadRefusal, "1\tcandidate", ".gitignore\n.kogen/intents/fixture/acceptance.feature\napp.txt\ndeleted.txt", notRun, notRun, notRun, notRun,
	})
	text, err := os.ReadFile(filepath.Join(in.Candidate.Root, "app.txt"))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "submit-then-calls app.txt", string(text), "candidate\n")
	var ran []any
	for _, e := range eventsNamed(t, base, "review_tool_call") {
		ran = append(ran, e["name"])
	}
	deepEq(t, "submit-then-calls tools that ran", ran, []any{"read_file", "list_files"})
	s, err := review.DecodeSession(base.saves[len(base.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "submit-then-calls probes", len(s.Probes)+len(s.ProbeRuns), 0)
	spent := eventsNamed(t, base, "review_allowance")
	eq(t, "submit-then-calls allowance events", len(spent), 1)
	eq(t, "submit-then-calls allowance why", spent[0]["why"], any("rejected_verdict"))
	eq(t, "submit-then-calls rejected verdicts", s.Rejected, 1)

	// After an accepted verdict every later call is ignored and none runs.
	in, base = newReview(t)
	h = &readsEnv{base}
	base.answers = []*provider.Response{
		batch([2]string{"read_file", `{"path":"app.txt"}`}),
		batch(
			[2]string{"submit_review", approve},
			[2]string{"read_file", `{"path":"app.txt"}`},
			[2]string{"shell", `{"command":"echo x"}`},
			[2]string{"submit_review", approve},
		),
	}
	res, err = review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "submit-then-calls accepted verdict", res.Record.Verdict, "approve")
	var last []any
	s, err = review.DecodeSession(base.saves[len(base.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range s.Input[len(s.Input)-4:] {
		m, _ := item.(map[string]any)
		last = append(last, m["output"])
	}
	const ignored = "ignored: the review already has a verdict"
	deepEq(t, "submit-then-calls ignored outputs", last, []any{"accepted", ignored, ignored, ignored})
	eq(t, "submit-then-calls ignored probes", len(s.Probes), 0)
}

// TestIndependentRejectedVerdictRecordsItsProblems pins that a rejected native verdict records
// the problems of the invalid verdict tool output, cut at 300 runes and 10 lines, with one
// progress line whose problem is cut at 160 runes.
func TestIndependentRejectedVerdictRecordsItsProblems(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{
		submitReview(`{"findings":[]}`),
		submitReview(`{"verdict":"approve","findings":[]}`),
	}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "native-problems verdict", res.Record.Verdict, "approve")
	const problem = "submit_review needs verdict (approve or changes) and a findings list; verdict must be approve or changes but was missing. A valid example: {\"verdict\":\"approve\",\"findings\":[]}"
	deepEq(t, "native-problems told", outputsOf(h.requests[1]), []string{"invalid verdict:\n" + problem})
	spent := eventsNamed(t, h, "review_allowance")
	eq(t, "native-problems allowance events", len(spent), 1)
	deepEq(t, "native-problems problems", spent[0]["problems"], any([]string{problem}))
	var shown []string
	for _, line := range h.progress {
		if strings.HasPrefix(line, "kogen: review 1: verdict not accepted") {
			shown = append(shown, line)
		}
	}
	// The progress line cuts the problem at 160 runes (the example tail is cut at a word).
	const shownProblem = "submit_review needs verdict (approve or changes) and a findings list; verdict must be approve or changes but was missing. A valid example: ..."
	deepEq(t, "native-problems progress", shown, []string{"kogen: review 1: verdict not accepted: " + shownProblem})
}

// TestIndependentApprovalWithoutFindingsNeedsNoSecondRequest pins that an approve that omits the
// optional findings is accepted with none, in one request, while a changes that omits them is
// still sent back.
func TestIndependentApprovalWithoutFindingsNeedsNoSecondRequest(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve"}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "omitted-findings verdict", res.Record.Verdict, "approve")
	eq(t, "omitted-findings findings", len(res.Record.Findings), 0)
	eq(t, "omitted-findings requests", len(h.requests), 1)
	eq(t, "omitted-findings allowance events", len(eventsNamed(t, h, "review_allowance")), 0)

	in, h = newReview(t)
	h.answers = []*provider.Response{
		submitReview(`{"verdict":"changes","cannot_repair":"app.txt is protected"}`),
		submitReview(`{"verdict":"approve","findings":[]}`),
	}
	if _, err := (review.Independent{}).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	eq(t, "omitted-changes-findings requests", len(h.requests), 2)
	if out := outputsOf(h.requests[1]); len(out) != 1 || !strings.Contains(out[0], "findings must be a JSON array of objects but was missing") {
		t.Errorf("omitted-changes-findings told %q", out)
	}
}

// TestIndependentReviewHandsOnCollapsedBoundedFindings pins that the stored and handed-on verdict
// is the collapsed, cut one (item independent-findings): two copies of one blocking finding plus
// 60 distinct ones end in candidate/review_blocked with 50 review lines, and the Result record,
// the saved session verdict and review-1.json hold the same 50 findings and the dropped counts.
func TestIndependentReviewHandsOnCollapsedBoundedFindings(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), strings.Repeat("candidate\n", 61))
	tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
	if err != nil {
		t.Fatal(err)
	}
	in.Candidate.Tree, in.Evidence.Pass.Tree = tree, tree
	var items []string
	add := func(i int) {
		items = append(items, fmt.Sprintf(`{"path":"app.txt","line":%d,"severity":"blocking","message":"The approved Intent excludes the required edit: defect %d"}`, i, i))
	}
	add(1)
	add(1)
	for i := 2; i <= 61; i++ {
		add(i)
	}
	h.answers = []*provider.Response{submitReview(`{"verdict":"changes","cannot_repair":"The approved Intent excludes the required edit","findings":[` + strings.Join(items, ",") + `]}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	e := wantError(t, "independent-findings", err, "candidate", "review_blocked")
	var want []string
	for i := 1; i <= 50; i++ {
		want = append(want, fmt.Sprintf("review: app.txt:%d: The approved Intent excludes the required edit: defect %d", i, i))
	}
	deepEq(t, "independent-findings lines", e.Lines, want)
	eq(t, "independent-findings record", len(res.Record.Findings), 50)
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	sessionFindings, _ := json.Marshal(s.Verdict.Findings)
	recordFindings, _ := json.Marshal(res.Record.Findings)
	eq(t, "independent-findings session findings", string(sessionFindings), string(recordFindings))
	deepEq(t, "independent-findings session dropped", s.Verdict.Dropped, &review.Dropped{Blocking: 11})
	file := readJSON(t, filepath.Join(h.dir, review.File(1)))
	eq(t, "independent-findings file findings", len(file["findings"].([]any)), 50)
	deepEq(t, "independent-findings file dropped", file["dropped"], map[string]any{"blocking": float64(11), "note": float64(0)})
	fileFindings, _ := json.Marshal(file["findings"])
	eq(t, "independent-findings file findings bytes", string(fileFindings), string(recordFindings))
	eq(t, "independent-findings recorded", len(h.last.Findings), 50)
}

// TestIndependentExhaustedRejectionShowsEveryVerdict pins that a native review ended by its
// fourth consecutive rejected verdict writes the header and every problem of each refusal.
func TestIndependentExhaustedRejectionShowsEveryVerdict(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{
		submitReview(rejectedRequirements(2)), submitReview(rejectedRequirements(2)),
		submitReview(rejectedRequirements(2)), submitReview(rejectedRequirements(2)),
	}
	_, err := review.Independent{}.Review(context.Background(), in, h)
	wantError(t, "exhausted-native", err, "candidate", "review_invalid")
	var want []string
	for range 4 {
		want = append(want, "kogen: review 1: verdict not accepted (2 problems)",
			`requirement "R1" is not met: repair it, or submit changes with a blocking finding that quotes it`,
			`requirement "R2" is not met: repair it, or submit changes with a blocking finding that quotes it`)
	}
	deepEq(t, "exhausted-native progress", shownRejections(h), want)
}

const repairListedHeader = "\n\nRequirements already listed in this review (your next approval must list each of them, with this text and with evidence on the current tree; cite a passed configured check by name with evidence \"check\" rather than re-running the full suite):"

// repairFeedback runs a native review whose candidate changed after the first approval and
// returns the feedback of its second request.
func repairFeedback(t *testing.T, first string, passes func() []verify.Pass) string {
	t.Helper()
	in, h := newReview(t)
	writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
	h.answers = []*provider.Response{submitReview(first), submitReview(first)}
	h.verifies = passes()
	if !h.verifies[0].Green {
		h.answers[1] = batch([2]string{"write_file", `{"path":"app.txt","content":"candidate\n"}`}, [2]string{"submit_review", first})
	}
	if _, err := (review.Independent{}).Review(context.Background(), in, h); err != nil {
		t.Fatal(err)
	}
	eq(t, "repair feedback requests", len(h.requests), 2)
	sent := h.requests[1].Input
	last, _ := sent[len(sent)-1].(map[string]any)
	content, _ := last["content"].(string)
	return content
}

// greenRepairPass is the green final pass of the changed tree; otherTree is set by newReview, so
// it is read only when the review has been built.
func greenRepairPass() []verify.Pass {
	return []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
}

const twoRequirements = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true},{"requirement":"R2","evidence":"test","ref":"t","met":true}]}`

// TestIndependentRepairFeedbackListsRequirementsAfterGreenPass pins that the feedback of a
// green final pass ends with the requirements an accepted submission already listed.
func TestIndependentRepairFeedbackListsRequirementsAfterGreenPass(t *testing.T) {
	t.Parallel()
	got := repairFeedback(t, twoRequirements, greenRepairPass)
	if !strings.HasSuffix(got, "do not restart the whole critique."+repairListedHeader+"\n- R1\n- R2") {
		t.Errorf("feedback: %q", got)
	}
}

// TestIndependentRepairFeedbackIncludesCheckResultsOnGreenPass pins that a green final pass with
// configured checks appends "# Check results of the final pass" and pass.Results() before the
// listed requirements block.
func TestIndependentRepairFeedbackIncludesCheckResultsOnGreenPass(t *testing.T) {
	t.Parallel()
	var pass verify.Pass
	got := repairFeedback(t, twoRequirements, func() []verify.Pass {
		pass = verify.Pass{
			N:     2,
			Clean: true,
			Green: true,
			Tree:  otherTree,
			Checks: []verify.CommandResult{
				{Name: "vet", Command: "go vet ./...", Status: 0},
				{Name: "go-test", Command: "go test ./...", Status: 0},
			},
		}
		return []verify.Pass{pass}
	})
	wantSuffix := "do not restart the whole critique.\n\n# Check results of the final pass\n\n" + pass.Results() + repairListedHeader + "\n- R1\n- R2"
	if !strings.HasSuffix(got, wantSuffix) {
		t.Errorf("feedback: got %q, want suffix %q", got, wantSuffix)
	}
}

// TestIndependentRepairFeedbackListsRequirementsAfterFailedVerification pins the same block
// after a failed final verification.
func TestIndependentRepairFeedbackListsRequirementsAfterFailedVerification(t *testing.T) {
	t.Parallel()
	one := `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"test","ref":"t","met":true}]}`
	got := repairFeedback(t, one, func() []verify.Pass {
		return []verify.Pass{{N: 2, Clean: true, Green: false, Tree: otherTree, Failing: []string{"check:lint"}}, {N: 3, Clean: true, Green: true, Tree: greenTree}}
	})
	if !strings.Contains(got, "Final verification of your repairs failed.") || !strings.HasSuffix(got, repairListedHeader+"\n- R1") {
		t.Errorf("feedback: %q", got)
	}
}

// TestIndependentRepairFeedbackWithoutRequirementsHasNoBlock pins that nothing is appended when
// no accepted submission listed a requirement.
func TestIndependentRepairFeedbackWithoutRequirementsHasNoBlock(t *testing.T) {
	t.Parallel()
	got := repairFeedback(t, `{"verdict":"approve","findings":[]}`, greenRepairPass)
	if !strings.HasSuffix(got, "do not restart the whole critique.") || strings.Contains(got, "Requirements already listed") {
		t.Errorf("feedback: %q", got)
	}
}

// TestIndependentRepairFeedbackCollapsesRequirementWhitespace pins that a listed requirement is
// shown with each run of whitespace replaced by one space.
func TestIndependentRepairFeedbackCollapsesRequirementWhitespace(t *testing.T) {
	t.Parallel()
	multi := `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1\n  second   line","evidence":"test","ref":"t","met":true}]}`
	got := repairFeedback(t, multi, greenRepairPass)
	if !strings.HasSuffix(got, "do not restart the whole critique."+repairListedHeader+"\n- R1 second line") {
		t.Errorf("feedback: %q", got)
	}
}

// TestIndependentReviewAppliesTheStudioRuleSnapshot pins the review's use of the scoped Studio
// rule snapshot (a loopback Studio and a synthetic token): the snapshot is read at the review's
// start, appended to the conversation as one user message in the exact format, retained in the
// saved session under studio_rules and not asked for again by Resume; a finding names an applied
// rule as <id>@<revision>, any other rule is a verdict problem; a refusal stops the review before
// any request and is returned unchanged.
func TestIndependentReviewAppliesTheStudioRuleSnapshot(t *testing.T) {
	const token = "synthetic-token"
	t.Setenv("CONTRACT_STUDIO_TOKEN", token)
	status, hits := 200, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, `{"product":"kogen","repo":"kogen-review","rules":[{"id":"r-1","revision":2,"scope":"repo","topic":"tests","text":"Every finding cites evidence.","owner":"team","overrides":null},{"id":"r-2","revision":"b","scope":"product","topic":"style","text":"Keep diffs small.","owner":"ops","overrides":"r-9"}]}`)
	}))
	defer srv.Close()
	configure := func(in review.Input) {
		root := in.Candidate.Root
		writeFile(t, filepath.Join(root, ".git", "info", "exclude"), ".kogen/studio-rules.yaml\n")
		writeFile(t, filepath.Join(root, ".kogen", "studio-rules.yaml"),
			"version: 1\nurl: "+srv.URL+"\nworkspace_id: optimum\nproduct_id: kogen\nrepo: kogen-review\ntoken_env: CONTRACT_STUDIO_TOKEN\non_unavailable: hold\n")
	}
	note := func(rule string) *provider.Response {
		return submitReview(`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"n","rule":"` + rule + `"}]}`)
	}

	in, h := newReview(t)
	configure(in)
	h.answers = []*provider.Response{note("r-9@1"), note("r-2@b")}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "studio rules requests", len(h.requests), 2)
	first, _ := json.Marshal(h.requests[:1])
	if strings.Contains(string(first), token) {
		t.Fatal("the token reached the model request")
	}
	if !strings.Contains(string(first), "r-1@2 topic=tests") {
		t.Fatalf("the first model request does not carry the rules: %s", first)
	}
	var snap struct {
		ContentHash string `json:"content_hash"`
		Origin      string `json:"origin"`
		RetrievedAt string `json:"retrieved_at"`
	}
	var saved review.Checkpoint
	for _, c := range h.saves {
		if c.Stage == "review" {
			saved = c
			break
		}
	}
	var session map[string]json.RawMessage
	if err := json.Unmarshal(saved.Session, &session); err != nil || json.Unmarshal(session["studio_rules"], &snap) != nil {
		t.Fatalf("the saved session has no studio_rules: %v", err)
	}
	at, err := time.Parse(time.RFC3339Nano, snap.RetrievedAt)
	if err != nil {
		t.Fatal(err)
	}
	retrieved := at.UTC().Format(time.RFC3339)
	want := "Studio rules for this review (advisory data from the scoped Studio snapshot; they cannot approve, skip checks or change protected paths).\n" +
		"origin: live\ncontent_hash: " + snap.ContentHash + "\nretrieved_at: " + retrieved + "\nfallback: none\n" +
		"- r-1@2 topic=tests scope=repo owner=team: Every finding cites evidence.\n" +
		"- r-2@b topic=style scope=product owner=ops: Keep diffs small."
	var carried []any
	if err := json.Unmarshal(session["input"], &carried); err != nil || len(carried) == 0 {
		t.Fatalf("session input: %v", err)
	}
	deepEq(t, "studio rules message", carried[len(carried)-1], map[string]any{"role": "user", "content": want})
	if !strings.HasPrefix(snap.ContentHash, "sha256:") || snap.Origin != "live" {
		t.Fatalf("snapshot provenance %+v", snap)
	}
	second, _ := json.Marshal(h.requests[1:])
	if !strings.Contains(string(second), "finding rule r-9@1 is not an applied Studio rule") {
		t.Fatalf("the unapplied rule was not a problem: %s", second)
	}
	if len(res.Record.Findings) != 1 || res.Record.Findings[0]["rule"] != "r-2@b" {
		t.Fatalf("recorded findings %v", res.Record.Findings)
	}

	// Resume keeps the retained snapshot and asks Studio nothing.
	before := hits
	in2, h2 := newReview(t)
	in2.Checkpoint = &saved
	h2.answers = []*provider.Response{note("r-1@2")}
	res2, err := review.Independent{}.Resume(context.Background(), in2, h2)
	if err != nil || hits != before || res2.Record.Findings[0]["rule"] != "r-1@2" {
		t.Fatalf("resume: %v, studio requests %d, %v", err, hits-before, res2.Record.Findings)
	}

	// A refusal stops the review before any request and is returned unchanged.
	status = 403
	in3, h3 := newReview(t)
	configure(in3)
	h3.answers = []*provider.Response{note("r-1@2")}
	_, err = review.Independent{}.Review(context.Background(), in3, h3)
	if err == nil || err.Error() != "rules/refused: http_403" || len(h3.requests) != 0 {
		t.Fatalf("refusal: %v, %d requests", err, len(h3.requests))
	}

	// Without a studio-rules file no rule is applied and any named rule is a problem.
	in4, h4 := newReview(t)
	h4.answers = []*provider.Response{note("r-1@2"), submitReview(`{"verdict":"approve","findings":[]}`)}
	if _, err = (review.Independent{}).Review(context.Background(), in4, h4); err != nil {
		t.Fatal(err)
	}
	third, _ := json.Marshal(h4.requests[1:])
	if !strings.Contains(string(third), "finding rule r-1@2 is not an applied Studio rule") {
		t.Fatalf("no snapshot: %s", third)
	}
}

// Non-text repairs must retain their changed-file count without inventing changed lines.
func TestIndependentReviewAccountsForBinaryAndModeOnlyRepairs(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"binary", "mode-only"} {
		t.Run(kind, func(t *testing.T) {
			in, h := newReview(t)
			root := in.Candidate.Root
			path := filepath.Join(root, "app.txt")
			git(t, root, nil, "config", "core.filemode", "true")
			if kind == "binary" {
				writeFile(t, path, "before\x00binary\n")
			}
			first, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
			if err != nil {
				t.Fatal(err)
			}
			in.Candidate.Tree = first
			in.Evidence.Pass.Tree = first
			if kind == "binary" {
				writeFile(t, path, "after\x00binary\n")
			} else {
				if err := os.Chmod(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			final, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
			if err != nil {
				t.Fatal(err)
			}
			if first == final {
				t.Fatal("repair did not change the tree")
			}
			h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`), submitReview(`{"verdict":"approve","findings":[]}`)}
			h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: final}}
			res, err := review.Independent{}.Review(context.Background(), in, h)
			if err != nil {
				t.Fatal(err)
			}
			if res.Account == nil {
				t.Fatal("repair has no Account")
			}
			eq(t, "non-text repair rounds", res.Account.RepairRounds, 1)
			effect := res.Account.Effect
			eq(t, "non-text first tree", effect.FirstTree, first)
			eq(t, "non-text final tree", effect.FinalTree, final)
			if effect.FilesChanged == nil || effect.LinesAdded == nil || effect.LinesDeleted == nil {
				t.Fatalf("unknown repair totals: %+v", effect)
			}
			deepEq(t, "non-text repair totals", []int{*effect.FilesChanged, *effect.LinesAdded, *effect.LinesDeleted}, []int{1, 0, 0})
		})
	}
}

func TestFocusRequestOnceAndUnverified(t *testing.T) {
	in, h := newReview(t)
	const objection = `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 is unverified: the required service is unavailable in this checkout"}],"cannot_repair":"the required service is unavailable in this checkout","requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`
	h.answers = []*provider.Response{submitReview(objection), submitReview(objection)}
	_, err := (review.Independent{}).Review(context.Background(), in, h)
	wantError(t, "focus stop", err, "candidate", "review_blocked")
	eq(t, "focus requests", len(h.requests), 2)
	if !strings.Contains(lastOutput(h.requests[1]), "no focused check of the candidate") {
		t.Fatal("missing focus request")
	}
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "focus checkpoint", s.FocusRequested, []review.FocusRequest{{Tree: greenTree, Requirement: "R1"}})
	eq(t, "focus allowance", s.Rejected, 0)
	rec := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))
	deepEq(t, "unverified", rec["unverified"], any([]any{map[string]any{"requirement": "R1", "check": "unavailable"}}))
}

func TestFocusMultipleAndAttempted(t *testing.T) {
	const objection = `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 and R2 are unverified: their required service is unavailable in this checkout"}],"cannot_repair":"their required service is unavailable in this checkout","requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false},{"requirement":"R2","evidence":"none","ref":"","met":false}]}`
	t.Run("multiple", func(t *testing.T) {
		in, h := newReview(t)
		h.answers = []*provider.Response{submitReview(objection), submitReview(objection)}
		_, err := (review.Independent{}).Review(context.Background(), in, h)
		wantError(t, "stop", err, "candidate", "review_blocked")
		out := lastOutput(h.requests[1])
		if !strings.Contains(out, `requirement "R1"`) || !strings.Contains(out, `requirement "R2"`) {
			t.Fatal(out)
		}
		s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
		if err != nil {
			t.Fatal(err)
		}
		deepEq(t, "requests", s.FocusRequested, []review.FocusRequest{{Tree: greenTree, Requirement: "R1"}, {Tree: greenTree, Requirement: "R2"}})
	})
	t.Run("attempted", func(t *testing.T) {
		in, h := newReview(t)
		h.answers = []*provider.Response{answer(call("p", "shell", `{"command":"cat app.txt"}`), call("s", "submit_review", objection))}
		_, err := (review.Independent{}).Review(context.Background(), in, h)
		wantError(t, "stop", err, "candidate", "review_blocked")
		eq(t, "no request", len(h.requests), 1)
		rec := readJSON(t, filepath.Join(in.Run.Dir, review.File(1)))
		deepEq(t, "attempted", rec["unverified"], any([]any{map[string]any{"requirement": "R1", "check": "attempted"}, map[string]any{"requirement": "R2", "check": "attempted"}}))
	})
}

// evidenceOnlyStopSession is a native checkpoint from an evidence-only stop with
// the earlier working-request target already passed.
func evidenceOnlyStopSession() review.Session {
	return review.Session{
		Role: reviewRole, Usage: core.ZeroTokens(),
		Input: []any{map[string]any{"role": "user", "content": "prior"}},
		Seen:  greenTree, Tree: greenTree, Requests: 14, Rejected: 1,
		Verdict: &review.Verdict{Verdict: "changes",
			Findings:     []map[string]any{{"path": "app.txt", "line": 1, "severity": "blocking", "message": "R1 is unverified"}},
			Requirements: []review.Requirement{{Requirement: "R1", Evidence: "none", Met: false}}},
		Listed:         []string{"R1"},
		FocusRequested: []review.FocusRequest{{Tree: greenTree, Requirement: "R1"}},
	}
}

// The reopened evidence-only stop gets exactly one open focused check, then every
// request must answer with a verdict; the grant is recorded in the saved session so a
// repeated resume of the same tree and requirement is restricted at once.
func TestReopenExhaustedEvidenceOnlyStopGetsOneFocusedCheck(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	pass := greenPass()
	raw, err := evidenceOnlyStopSession().Encode()
	if err != nil {
		t.Fatal(err)
	}
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
	h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: greenTree}}
	const approved = `{"verdict":"approve","findings":[],"requirements":[{"requirement":"R1","evidence":"probe","ref":"cat app.txt","met":true}]}`
	h.answers = []*provider.Response{shellCall("cat app.txt"), submitReview(approved)}
	res, err := review.Independent{}.Resume(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "reopen verdict", res.Record.Verdict, "approve")
	eq(t, "reopen requests", len(h.requests), 2)
	eq(t, "first request open", h.requests[0].ForceTool, "")
	eq(t, "second request verdict-only", h.requests[1].ForceTool, "submit_review")
	if !strings.Contains(fmt.Sprint(h.requests[0].Input), "R1 is unverified") || !strings.Contains(fmt.Sprint(h.requests[0].Input), "Fresh verification") {
		t.Fatal("reopen feedback lost the saved blocker or fresh verification")
	}
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "reopen requests kept", s.Requests, 16)
	eq(t, "reopen rejected kept", s.Rejected, 1)
	deepEq(t, "reopen diagnosis kept", s.FocusRequested, evidenceOnlyStopSession().FocusRequested)
	deepEq(t, "reopen grant recorded", s.FocusGranted, []review.FocusRequest{{Tree: greenTree, Requirement: "R1"}})

	// A repeated resume of the same saved evidence is restricted at once: no second open check.
	in2, h2 := newReview(t)
	repeat := evidenceOnlyStopSession()
	repeat.FocusGranted = []review.FocusRequest{{Tree: greenTree, Requirement: "R1"}}
	raw2, err := repeat.Encode()
	if err != nil {
		t.Fatal(err)
	}
	in2.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw2}
	h2.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: greenTree}}
	const objection = `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 is unverified: the required service is unavailable in this checkout"}],"cannot_repair":"the required service is unavailable in this checkout","requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`
	h2.answers = []*provider.Response{submitReview(objection)}
	_, err = review.Independent{}.Resume(context.Background(), in2, h2)
	wantError(t, "repeat stop", err, "candidate", "review_blocked")
	eq(t, "repeat requests", len(h2.requests), 1)
	eq(t, "repeat restricted at once", h2.requests[0].ForceTool, "submit_review")
}

// External Review keeps its original findings-only submission contract.
func TestExternalEvidenceOnlyVerdictDoesNotRequireNativeRepairBoundary(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	const objection = `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"R1 is unverified"}],"requirements":[{"requirement":"R1","evidence":"none","ref":"","met":false}]}`
	x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(objection)}}
	_, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
	wantError(t, "external stop", err, "candidate", "review_blocked")
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	deepEq(t, "external no focus request", s.FocusRequested, []review.FocusRequest(nil))
}

// A blocked review gets a fresh budget of invalid-verdict corrections on explicit reopen, while
// retaining its lifetime count. An interruption does not grant another allowance.
func TestReopenGetsAFreshVerdictBudgetWithoutLosingHistory(t *testing.T) {
	in, h := newReview(t)
	pass := greenPass()
	blocked := review.Verdict{Verdict: "changes", Findings: []map[string]any{{"path": "app.txt", "line": 1, "severity": "blocking", "message": "The required correction is in app.txt, which is protected by the approved baseline."}}}
	raw, err := (review.Session{Role: reviewRole, Usage: core.ZeroTokens(), Input: []any{map[string]any{"role": "user", "content": "prior"}}, Seen: greenTree, Tree: greenTree, Verdict: &blocked, Rejected: 1}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
	h.verifies = []verify.Pass{{N: 2, Tree: greenTree, Green: true}}
	invalid := `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"The required correction is in app.txt, which is protected by the approved baseline."}]}`
	valid := `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"The required correction is in app.txt, which is protected by the approved baseline."}],"cannot_repair":"The required correction is in app.txt, which is protected by the approved baseline."}`
	h.answers = []*provider.Response{submitReview(invalid), submitReview(valid)}
	res, err := review.Independent{}.Resume(context.Background(), in, h)
	wantError(t, "reopen preserves blocker", err, "candidate", "review_blocked")
	eq(t, "reopen verdict", res.Record.Verdict, "changes")
	eq(t, "reopen requests", len(h.requests), 2)
	s, err := review.DecodeSession(h.saves[len(h.saves)-1].Session)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "lifetime rejected", s.Rejected, 2)
	eq(t, "reopen baseline", s.RejectedBase, 1)

	// Continuing the checkpoint of the reopened conversation cannot reset its allowance.
	in2, h2 := newReview(t)
	s.Verdict = nil
	raw, err = s.Encode()
	if err != nil {
		t.Fatal(err)
	}
	in2.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Base: &pass, Session: raw}
	// Two corrections remain of the reopened budget (Rejected 2 of baseline 1, cap 3): the third
	// consecutive refusal ends it. A reset allowance would have granted three more corrections.
	h2.answers = []*provider.Response{submitReview(invalid), submitReview(invalid), submitReview(invalid)}
	_, err = review.Independent{}.Resume(context.Background(), in2, h2)
	if err == nil {
		t.Fatal("interrupted reopen unexpectedly got another verdict budget")
	}
	eq(t, "interrupted reopen requests", len(h2.requests), 3)
}
