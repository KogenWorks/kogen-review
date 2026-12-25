package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// screen is a saved candidate whose Intent declares one design reference: the green pass keeps
// capture old of greenTree, and the pass scripted for the edited tree keeps capture new of
// otherTree. The files live under the ignored run folder, so they leave the trees as they are.
type screen struct {
	in       review.Input
	h        *fakeEnv
	refFile  string
	refSHA   string
	old, new verify.KeptCapture
}

func newScreen(t *testing.T) screen {
	t.Helper()
	return newScreenEntry(t, "")
}

// newScreenEntry is newScreen with the further JSON fields in the entry of the design reference.
func newScreenEntry(t *testing.T, fields string) screen {
	t.Helper()
	in, h := newReview(t)
	picture := func(name string, width int) string {
		img := image.NewRGBA(image.Rect(0, 0, width, 1))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(in.Candidate.Root, filepath.FromSlash(name)), b.String())
		return core.HashHex(b.Bytes())
	}
	s := screen{h: h, refFile: ".kogen/local/design/a.png"}
	s.refSHA = picture(s.refFile, 1)
	capture := func(n int, tree string) verify.KeptCapture {
		path := fmt.Sprintf(".kogen/local/runs/fixture-run/captures-%d/a.png", n)
		return verify.KeptCapture{Name: "a.png", Path: path, SHA256: picture(path, n+1), Tree: tree}
	}
	s.old, s.new = capture(1, greenTree), capture(2, otherTree)
	in.Intent.Text += "\n```kogen-design-reference\n" +
		`[{"file":"` + s.refFile + `","sha256":"` + s.refSHA + `","governs":"Primary screen","capture":"a.png"` + fields + `}]` + "\n```\n"
	writeFile(t, filepath.Join(in.Candidate.Root, ".kogen", "local", "knowledge", "review.md"),
		"## Intentional omissions\n\n### Search button shown (dec-search, accepted decision)\n")
	in.Evidence.Pass.Acceptance = keeping(s.old)
	s.in = in
	return s
}

func keeping(c verify.KeptCapture) *verify.Acceptance {
	return &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{c}}}
}

// edited is the pass of the edited tree, keeping the new capture.
func (s screen) edited(green bool) verify.Pass {
	return verify.Pass{N: 2, Clean: true, Green: green, Tree: otherTree, Acceptance: keeping(s.new)}
}

// approval is a submit_review approval whose one row names the capture sha and tree.
func (s screen) approval(sha, tree string) string {
	return fmt.Sprintf(`{"verdict":"approve","findings":[],"design_references":[{"file":%q,"reference_sha256":%q,"capture_sha256":%q,"capture_tree":%q,"same":"yes","differences":[]}]}`,
		s.refFile, s.refSHA, sha, tree)
}

// external runs an external review whose first round edits app.txt when edit is set.
func (s screen) external(t *testing.T, edit bool, rounds ...string) (review.Result, []executor.Input) {
	t.Helper()
	x := &fakeExecutor{t: t}
	for _, r := range rounds {
		x.results = append(x.results, structured(r))
	}
	round := s.in.Tools.Round
	s.in.Tools.Round = func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
		if edit {
			writeFile(t, filepath.Join(s.in.Candidate.Root, "app.txt"), otherText)
			edit = false
		}
		return round(ctx, sess, in)
	}
	desc := externalDescriptor()
	desc.RoleCapabilities = map[string]executor.RoleCapabilities{executor.RoleReview: {Images: true}}
	res, err := review.NewExternal(x, desc, 8).Review(context.Background(), s.in, s.h)
	if err != nil {
		t.Fatal(err)
	}
	return res, x.inputs
}

// assertCaptureReturned fails unless text holds the design-reference instruction and c's line.
func assertCaptureReturned(t *testing.T, text string, c verify.KeptCapture) {
	t.Helper()
	for _, want := range []string{
		"For each kogen-design-reference entry, open both the reference file",
		fmt.Sprintf("Kept acceptance captures:\n- name: a.png, path: %s, sha256: %s, tree: %s\n", c.Path, c.SHA256, c.Tree),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text to the reviewer: got %q, want it to contain %q", text, want)
		}
	}
}

func (s screen) assertApprovedWithNewRow(t *testing.T, res review.Result) {
	t.Helper()
	eq(t, "verdict", res.Record.Verdict, "approve")
	eq(t, "approved tree", res.Record.Tree, otherTree)
	eq(t, "verifications left", len(s.h.verifies), 0)
	rows, err := json.Marshal(readJSON(t, filepath.Join(s.h.dir, review.File(1)))["design_references"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rows), s.new.SHA256) || !strings.Contains(string(rows), otherTree) {
		t.Errorf("recorded rows: got %s, want the row of the new capture", rows)
	}
}

func TestExternalRepairedScreenComparesTheNewCapture(t *testing.T) {
	t.Parallel()
	s := newScreen(t)
	s.h.verifies = []verify.Pass{s.edited(true)}
	res, inputs := s.external(t, true, s.approval(s.old.SHA256, s.old.Tree), s.approval(s.new.SHA256, s.new.Tree))
	eq(t, "rounds", len(inputs), 2)
	eq(t, "refused verdicts", len(eventsNamed(t, s.h, "review_allowance")), 0)
	assertCaptureReturned(t, inputs[1].Feedback, s.new)
	s.assertApprovedWithNewRow(t, res)
}

func TestExternalRepairedScreenRefusesTheOldHashWithTheNewTree(t *testing.T) {
	t.Parallel()
	s := newScreen(t)
	s.h.verifies = []verify.Pass{s.edited(true)}
	res, inputs := s.external(t, true, s.approval(s.old.SHA256, s.old.Tree),
		s.approval(s.old.SHA256, s.new.Tree), s.approval(s.new.SHA256, s.new.Tree))
	eq(t, "rounds", len(inputs), 3)
	eq(t, "refused verdicts", len(eventsNamed(t, s.h, "review_allowance")), 1)
	want := fmt.Sprintf("capture_sha256 does not match; the kept acceptance capture is path %s, sha256 %s, tree %s", s.new.Path, s.new.SHA256, otherTree)
	if !strings.Contains(inputs[2].Feedback, want) {
		t.Errorf("refusal: got %q, want it to contain %q", inputs[2].Feedback, want)
	}
	s.assertApprovedWithNewRow(t, res)
}

func TestExternalRepairedScreenWrongHashNamesTheKeptCapture(t *testing.T) {
	t.Parallel()
	s := newScreen(t)
	_, inputs := s.external(t, false, s.approval(strings.Repeat("0", 64), s.old.Tree), s.approval(s.old.SHA256, s.old.Tree))
	eq(t, "rounds", len(inputs), 2)
	want := fmt.Sprintf("the kept acceptance capture is path %s, sha256 %s, tree %s", s.old.Path, s.old.SHA256, greenTree)
	if !strings.Contains(inputs[1].Feedback, want) {
		t.Errorf("refusal: got %q, want it to contain %q", inputs[1].Feedback, want)
	}
}

// differing is a submit_review approval whose one row has same "no" and the differences.
func (s screen) differing(t *testing.T, c verify.KeptCapture, differences ...string) string {
	t.Helper()
	list, err := json.Marshal(differences)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Replace(s.approval(c.SHA256, c.Tree), `"same":"yes","differences":[]`, `"same":"no","differences":`+string(list), 1)
}

const (
	searchShown = "A Search button is shown; the picture has none."
	tileMissing = "The icon tile is missing."
	searchEntry = `,"accepted_differences":[{"difference":"` + searchShown + `","decision":"dec-search"}]`
)

// acceptedLines are the progress lines of accepted differences.
func acceptedLines(h *fakeEnv) []string {
	var lines []string
	for _, line := range h.progress {
		if strings.Contains(line, "accepted difference from") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestExternalUnacceptedDifferenceRefusesTheApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, fields string }{
		{"no field", ""},
		{"plain string", `,"accepted_differences":"` + tileMissing + `"`},
		{"another difference accepted", searchEntry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newScreenEntry(t, tc.fields)
			differences := []string{tileMissing}
			if tc.fields == searchEntry {
				differences = []string{searchShown, tileMissing}
			}
			_, inputs := s.external(t, false, s.differing(t, s.old, differences...), s.approval(s.old.SHA256, s.old.Tree))
			eq(t, "rounds", len(inputs), 2)
			want := `design reference "` + s.refFile + `": "` + tileMissing + `"; repair it, or submit changes with a blocking finding that names it`
			if !strings.Contains(inputs[1].Feedback, want) {
				t.Errorf("refusal: got %q, want it to contain %q", inputs[1].Feedback, want)
			}
			if strings.Contains(inputs[1].Feedback, searchShown) {
				t.Errorf("refusal: got %q, want it not to quote the accepted difference", inputs[1].Feedback)
			}
		})
	}
}

func TestExternalSecondRowOfAFileIsJudged(t *testing.T) {
	t.Parallel()
	s := newScreen(t)
	second := s.differing(t, s.old, tileMissing)
	row := second[strings.Index(second, `[{`)+1 : strings.LastIndex(second, `]}`)]
	two := strings.TrimSuffix(s.approval(s.old.SHA256, s.old.Tree), `]}`) + "," + row + `]}`
	_, inputs := s.external(t, false, two, s.approval(s.old.SHA256, s.old.Tree))
	eq(t, "rounds", len(inputs), 2)
	if !strings.Contains(inputs[1].Feedback, tileMissing) {
		t.Errorf("refusal: got %q, want it to contain %q", inputs[1].Feedback, tileMissing)
	}
}

func TestExternalAcceptedDifferenceIsRecordedAndShown(t *testing.T) {
	t.Parallel()
	s := newScreenEntry(t, searchEntry)
	broken := strings.Replace(searchShown, " ", "\n", 1)
	res, inputs := s.external(t, false, s.differing(t, s.old, broken))
	eq(t, "rounds", len(inputs), 1)
	eq(t, "verdict", res.Record.Verdict, "approve")
	rows, err := json.Marshal(readJSON(t, filepath.Join(s.h.dir, review.File(1)))["design_references"])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"same":"no"`, `"differences":["A\nSearch button is shown; the picture has none."]`} {
		if !strings.Contains(string(rows), want) {
			t.Errorf("recorded rows: got %s, want %s", rows, want)
		}
	}
	deepEq(t, "accepted difference progress", acceptedLines(s.h),
		[]string{"kogen: review 1: accepted difference from " + s.refFile + ": " + searchShown})
}

func TestExternalRepairedScreenJudgesDifferencesAfterTheVerification(t *testing.T) {
	t.Parallel()
	s := newScreenEntry(t, searchEntry)
	s.h.verifies = []verify.Pass{s.edited(true)}
	res, inputs := s.external(t, true, s.differing(t, s.old, searchShown, tileMissing),
		s.differing(t, s.new, searchShown, tileMissing), s.differing(t, s.new, searchShown))
	eq(t, "rounds", len(inputs), 3)
	eq(t, "refused verdicts", len(eventsNamed(t, s.h, "review_allowance")), 1)
	if strings.Contains(inputs[1].Feedback, "not accepted") {
		t.Errorf("answer to the edited tree: got %q, want no refusal of a difference", inputs[1].Feedback)
	}
	if !strings.Contains(inputs[2].Feedback, tileMissing) {
		t.Errorf("refusal: got %q, want it to contain %q", inputs[2].Feedback, tileMissing)
	}
	eq(t, "verdict", res.Record.Verdict, "approve")
	deepEq(t, "accepted difference progress", acceptedLines(s.h),
		[]string{"kogen: review 1: accepted difference from " + s.refFile + ": " + searchShown})
}

// respond is one model answer of the calls, each {name, arguments}.
func respond(calls ...[2]string) *provider.Response {
	r := &provider.Response{Usage: provider.Usage{Input: 10, Output: 2}}
	for i, c := range calls {
		r.Items = append(r.Items, map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call-%s-%d", c[0], i), "name": c[0], "arguments": c[1]})
	}
	return r
}

var editCall = [2]string{"write_file", `{"path":"app.txt","content":"candidate, edited after the green pass\n"}`}

// compare opens the reference and the new capture and then approves with the new capture's row.
func (s screen) compare() []*provider.Response {
	return []*provider.Response{
		respond([2]string{"view_image", `{"path":"` + s.refFile + `"}`}, [2]string{"view_image", `{"path":"` + s.new.Path + `"}`}),
		submitReview(s.approval(s.new.SHA256, s.new.Tree)),
	}
}

// lastText is the content or output of the last item of a request's input.
func lastText(input []any) string {
	m, _ := input[len(input)-1].(map[string]any)
	if text, ok := m["output"].(string); ok {
		return text
	}
	text, _ := m["content"].(string)
	return text
}

func TestIndependentRepairedScreenReturnsTheNewCapture(t *testing.T) {
	t.Parallel()
	for _, green := range []bool{true, false} {
		t.Run(fmt.Sprintf("green %v", green), func(t *testing.T) {
			t.Parallel()
			s := newScreen(t)
			s.h.verifies = []verify.Pass{s.edited(green)}
			first := respond(editCall, [2]string{"submit_review", s.approval(s.old.SHA256, s.old.Tree)})
			s.h.answers = []*provider.Response{first}
			if green {
				s.h.answers = append(s.h.answers, s.compare()...)
			} else {
				s.h.answers = append(s.h.answers, submitReview(`{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected"}]}`))
			}
			res, err := review.Independent{}.Review(context.Background(), s.in, s.h)
			if len(s.h.requests) < 2 {
				t.Fatalf("requests: got %d, want the approval returned to the reviewer (err %v)", len(s.h.requests), err)
			}
			assertCaptureReturned(t, lastText(s.h.requests[1].Input), s.new)
			if !green {
				wantError(t, "still red", err, "candidate", "review_blocked")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "requests", len(s.h.requests), 3)
			s.assertApprovedWithNewRow(t, res)
		})
	}
}

// longFeedback is a fakeEnv whose failure feedback is longer than the tool output cut.
type longFeedback struct{ *fakeEnv }

func (longFeedback) Feedback(verify.Pass, string) string {
	return strings.Repeat("failure line\n", 20000)
}

func TestIndependentRefreshAnswerNamesTheNewCapture(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		green bool
		tree  string // the tree the verification measured
	}{
		{"green", true, ""},
		{"long failure", false, ""},
		{"changed while verified", true, "green"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newScreen(t)
			pass := s.edited(tc.green)
			if tc.tree != "" {
				pass.Tree = greenTree
			}
			s.h.verifies = []verify.Pass{pass}
			s.h.answers = []*provider.Response{
				respond(editCall),
				respond([2]string{"submit_review", `{"refresh_verification":true}`}),
				submitReview(`{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected"}]}`),
			}
			_, err := review.Independent{}.Review(context.Background(), s.in, longFeedback{s.h})
			wantError(t, "blocked", err, "candidate", "review_blocked")
			answer := lastText(s.h.requests[2].Input)
			if !strings.HasPrefix(answer, "refresh_verification: ") {
				t.Fatalf("answer: %q", answer)
			}
			assertCaptureReturned(t, answer, s.new)
		})
	}
}

func TestIndependentReopenedScreenNamesTheNewCapture(t *testing.T) {
	t.Parallel()
	s := newScreen(t)
	pass := s.in.Evidence.Pass
	writeFile(t, filepath.Join(s.in.Candidate.Root, "app.txt"), otherText)
	raw, err := review.Session{Role: reviewRole, Usage: core.ZeroTokens(), Seen: otherTree, Tree: otherTree,
		Verdict: &review.Verdict{Verdict: "changes", Findings: []map[string]any{{"path": "app.txt", "line": 1, "severity": "blocking", "message": "broken"}}}}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	s.in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
	s.h.verifies = []verify.Pass{s.edited(true)}
	s.h.answers = s.compare()
	res, err := review.Independent{}.Resume(context.Background(), s.in, s.h)
	if err != nil {
		t.Fatal(err)
	}
	assertCaptureReturned(t, lastText(s.h.requests[0].Input), s.new)
	s.assertApprovedWithNewRow(t, res)
}
