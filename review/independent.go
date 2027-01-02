// Package review is the independent review and repair of a green candidate (chapter 06): the
// native reviewer (Independent) and the reviewer served by an external executor (External), each
// a Reviewer of a saved candidate (contract.go), with the reviewer's own saved session and
// model-facing policy (policy.go). It imports no other package of this module.
package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/agent"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

// The independent review and repair (chapter 06). After a green pass one reviewer, in a
// fresh conversation that never sees the builder's, reads the approved Intent and the
// candidate's source (the Build's review material), repairs supported defects with the file
// and command tools and submits a verdict. Changed contents are verified externally; failures
// return to this same reviewer conversation. An unresolved blocker ends the Build instead of
// restarting the builder, and an explicit resume reopens it under the same reviewer.
//
// The reviewer's own state is kept in the Continuation (`Pass` is the pass under review and
// `Review` the session below), so a resume continues the very same conversation:
//
//	{"role":     {provider, model, effort},
//	 "input":    the reviewer's conversation (replay items, tool outputs, user messages),
//	 "usage":    {input, cached, output, reasoning} of this review so far,
//	 "attempts": [{pass, tree, verdict, findings}] earlier submitted verdicts of this review,
//	 "verdict":  {verdict, findings} the submitted verdict (stages review_verify and
//	              review_retry_verify only),
//	 "tree":     the candidate tree the verdict judged (same stages)}
//
// In the stage `review` the input is the conversation to send next; in `review_verify` the
// conversation after the verdict; in `review_retry_verify` the conversation the explicit
// resume continues after fresh verification.

// readOnlyTools are the native tools that still run after a refused submit_review in the same response.
var readOnlyTools = []string{"read_file", "view_image", "list_files", "search_text"}

// ToolNames are the native tools the reviewer is given (besides submit_review).
var ToolNames = []string{"read_file", "view_image", "list_files", "search_text", "write_file", "shell"}

// Verdict is a valid submission of submit_review.
type Verdict struct {
	Verdict      string           `json:"verdict"`
	CannotRepair string           `json:"cannot_repair,omitempty"`
	Findings     []map[string]any `json:"findings"`
	// Dropped counts the findings the per-severity cut (maxFindings) dropped; nil when it
	// dropped none.
	Dropped *Dropped `json:"dropped,omitempty"`
	// Requirements is the reviewer's evidence for each requirement of the approved Intent (none
	// when the submission had no requirements).
	Requirements []Requirement `json:"requirements,omitempty"`
	// DesignReferences is the reviewer's visual comparison rows for kogen-design-reference
	// entries of the approved Intent (none when the submission had none).
	DesignReferences []DesignReference `json:"design_references,omitempty"`
	// AcceptedDifferences is the progress text of each difference of an approval's comparison
	// rows that the approved Intent accepts, shown when the approval is accepted.
	AcceptedDifferences []string `json:"accepted_differences,omitempty"`
}

// Dropped is the number of blocking and of note findings a verdict's cut dropped.
type Dropped struct {
	Blocking int `json:"blocking"`
	Note     int `json:"note"`
}

// maxFindings is the most findings of each severity a verdict keeps: at most this many
// blocking and this many note findings; later ones are dropped in submitted order.
const maxFindings = 50

// Requirement is one entry of a verdict's requirements: a requirement of the approved Intent,
// the kind of evidence for it (test, acceptance, check, probe or none), its reference (the test,
// acceptance step, configured check name or the exact shell command of the probe) and whether the
// evidence shows the candidate meets it.
type Requirement struct {
	Requirement string `json:"requirement"`
	Evidence    string `json:"evidence"`
	Ref         string `json:"ref"`
	Met         bool   `json:"met"`
	// Rendered is the rendered observation the row records (nil when it records none): the
	// observed surface, visible copy, accessible role and accessible name. It is kept as
	// submitted; only a locked copy obligation of the approved Intent is judged by it.
	Rendered map[string]any `json:"rendered,omitempty"`
}

// ProbeRun is one shell call of a review: its command, the exit status the shell tool reported
// (nil when its result has none, as a refused call's) and the candidate's tree right after it.
type ProbeRun struct {
	Ref     string `json:"ref,omitempty"` // absent for runs recorded before references were emitted
	Command string `json:"command"`
	Status  *int   `json:"status"`
	Tree    string `json:"tree"`
	// Refused are the operations the reviewer's restriction reported refusing during the call.
	Refused []string `json:"refused,omitempty"`
}

type FocusRequest struct {
	Tree        string `json:"tree"`
	Requirement string `json:"requirement"`
}

// Submitted is one submitted verdict of a review: the pass it followed and the tree it
// judged.
type Submitted struct {
	Pass     int              `json:"pass"`
	Tree     string           `json:"tree"`
	Verdict  string           `json:"verdict"`
	Findings []map[string]any `json:"findings"`
}

// Session is the reviewer's saved state (see above): what Continuation.Review holds.
type Session struct {
	Role     project.Role `json:"role"`
	Input    []any        `json:"input"`
	Usage    core.Tokens  `json:"usage"`
	Attempts []Submitted  `json:"attempts"`
	Verdict  *Verdict     `json:"verdict,omitempty"`
	Tree     string       `json:"tree,omitempty"`
	// Seen is the seen tree: the tree whose bytes the reviewer holds. An approval binds only
	// it. Empty (a session saved without one): the tree of the checkpoint's pass.
	Seen string `json:"seen_tree,omitempty"`
	// Refreshed: this review already used its one refresh_verification request, in this
	// conversation or in a continuation resumed from a checkpoint; a second request is refused.
	Refreshed bool `json:"refreshed,omitempty"`
	// GreenTree is the latest green tree: the tree of the most recent green pass the review
	// holds (the pass it began with, or a green pass Env.Verify returned for it later). Empty
	// (a session saved without one): the green base the checkpoint records, else the pass's tree.
	GreenTree string `json:"green_tree,omitempty"`
	// Tools are the tool definitions the reviewer conversation was given; a continued
	// conversation keeps them (empty: the current reviewer tools).
	Tools    []any `json:"tools,omitempty"`
	Requests int   `json:"requests,omitempty"`
	// Rejected and NoTool are the allowances this review has consumed: a rejected
	// submit_review (after the unread-progress exemption) is sent back up to rejectedVerdictCap
	// times, and a prose-only
	// turn (a model response without a tool call) is sent back with a reminder once per run of
	// consecutive prose-only turns, at most noToolReminderCap times, independently of each
	// other. Restored: the reviewer made a tool call since the last reminder, so the next
	// prose-only turn gets a reminder again. ProseTurns, ForcedRequests (the answered requests
	// that required a tool) and ForcedAnswered (those answered with a tool call) count
	// the review's turns for the record of a review that ends because of prose-only turns.
	// Remind marks the pending reminder: the next request requires read_file while parts
	// are unread, otherwise submit_review, where the route supports it.
	// PrevUnread retains the last unread count for the below-target verdict allowance
	// and to distinguish the first unread working-budget turn from a stall.
	// Reopened marks the reopened conversation of a blocked review. All of them
	// travel with the checkpoint, so an interruption or a working-window reset keeps them.
	Rejected int `json:"rejected_verdicts,omitempty"`
	// RejectedBase is the lifetime count at the last explicit blocked-review reopen.
	// It persists across interruptions so only the reopen grants a fresh retry.
	RejectedBase   int  `json:"rejected_verdicts_base,omitempty"`
	NoTool         int  `json:"no_tool_reminders,omitempty"`
	Restored       bool `json:"no_tool_restored,omitempty"`
	ProseTurns     int  `json:"prose_turns,omitempty"`
	ForcedRequests int  `json:"forced_requests,omitempty"`
	ForcedAnswered int  `json:"forced_answered_with_tool,omitempty"`
	Remind         bool `json:"remind,omitempty"`
	PrevUnread     int  `json:"prev_unread,omitempty"`
	Reopened       bool `json:"reopened,omitempty"`
	// PendingRead tracks the bounded opportunity for queued required output to reach a
	// response; it is not delivery credit and survives interruption.
	PendingRead pendingRead `json:"pending_read,omitempty"`
	// Repaired: a verdict of this review was already judged and sent back, so the pass it now
	// works from may hold the reviewer's own verified edits rather than the builder's tree.
	Repaired       bool `json:"repaired,omitempty"`
	ReturnedRepair bool `json:"returned_repair,omitempty"`
	// Probes are the commands of the shell calls this review ran, in order: the probes its
	// verdict's requirements may cite.
	Probes []string `json:"probes,omitempty"`
	// ProbeRuns are those shell calls with the exit status the tool reported and the candidate's
	// tree right after the call: what a probe a requirement cites is judged by.
	ProbeRuns      []ProbeRun     `json:"probe_runs,omitempty"`
	FocusRequested []FocusRequest `json:"focus_requested,omitempty"`
	// FocusGranted are the focused-check rooms an explicit reopen of an exhausted evidence-only
	// stop granted, keyed by tree and requirement identity like FocusRequested: a room recorded
	// for a tree and requirement is never granted again. FocusOpen marks the one open request the
	// latest grant allows before every request must answer with a verdict; it is cleared once
	// that request has been answered.
	FocusGranted []FocusRequest `json:"focus_granted,omitempty"`
	FocusOpen    bool           `json:"focus_open,omitempty"`
	// ToolEvidence survives resets and resume, so repeating a tool result on the
	// same tree is not new diagnosis. ToolProgress describes the last answered turn.
	ToolEvidence map[string]bool `json:"tool_evidence,omitempty"`
	ToolProgress bool            `json:"tool_progress,omitempty"`
	// Listed are the requirement texts of the submissions of this review that were accepted (a
	// refused submission lists nothing), one text per identity (the text without leading and
	// trailing whitespace, each run of whitespace as one space, letter case ignored) in its first
	// accepted spelling and in the order first accepted: a later approval cannot drop one.
	Listed            []string `json:"listed_requirements,omitempty"`
	RepairRounds      int      `json:"repair_rounds,omitempty"`
	FailureIdentities []string `json:"failure_identities,omitempty"`
	FailureStreak     int      `json:"failure_streak,omitempty"`
	// SyntheticBlock marks a repair-limit stop, which is not a submitted verdict.
	SyntheticBlock bool `json:"synthetic_block,omitempty"`
	// Windows are the working-context windows this review archived when its Env refused a
	// request over the request ceiling, and ResetUnread the pinned parts still unread at the
	// latest of those resets (reset.go). Once the review reset, only parts also in ResetUnread
	// count as unread.
	Windows     []Window `json:"windows,omitempty"`
	ResetUnread []string `json:"reset_unread,omitempty"`
	// Blockers are the blocking findings of every valid verdict this review submitted
	// (<path>:<line>: <message>), each verdict once, and WallMS the wall time of the calls that
	// ran it up to this checkpoint: the review's account (account.go) sums them over a resume.
	Blockers []string `json:"blockers,omitempty"`
	WallMS   int64    `json:"wall_ms,omitempty"`
	// OpenedImages are the repo-relative paths this native review opened successfully with
	// view_image, retained across working-context resets and resume.
	OpenedImages []string `json:"opened_images,omitempty"`
}

// Encode is the JSON a checkpoint keeps of the session.
func (s Session) Encode() (json.RawMessage, error) {
	s.Attempts = core.NonNil(s.Attempts)
	for i := range s.Attempts {
		s.Attempts[i].Findings = core.NonNil(s.Attempts[i].Findings)
	}
	if s.Verdict != nil {
		v := *s.Verdict
		v.Findings = core.NonNil(v.Findings)
		s.Verdict = &v
	}
	s.Input = core.NonNil(s.Input)
	return core.EncodeJSON(s)
}

// DecodeSession reads a session a checkpoint kept.
func DecodeSession(raw json.RawMessage) (Session, error) {
	var s Session
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&s); err != nil {
		return s, err
	}
	// A checkpoint holds exactly one session value: only whitespace may follow it.
	var rest json.RawMessage
	if err := dec.Decode(&rest); err != io.EOF {
		if err == nil {
			err = errors.New("review session: unexpected data after the session value")
		}
		return Session{}, err
	}
	return s, nil
}

// Independent is the native independent reviewer; its zero value is the reviewer.
type Independent struct{}

var _ Reviewer = Independent{}

// run is one independent review in progress: its input, what it asks of its caller, the pass
// under review and the session.
type run struct {
	in          Input
	env         Env
	pass        verify.Pass
	checked     bool
	sess        Session
	tools       []any
	nativeTools *tools.Tools
	// external: the reviewer is an external executor; its source is delivered as complete
	// Kogen-owned prompt data (external.go), not as pinned parts it must read.
	external bool
	// base is the green pass the review session was started from (nil when a resumed native
	// session has none); it is recorded in every checkpoint of the session (Checkpoint.Base).
	base *verify.Pass
	// invalid is set when the review ended without a valid verdict.
	invalid *Invalid
	// began is when the call that runs the review started and wallBase the wall time of the
	// calls before it (a resumed checkpoint's); first is the tree of the green pass the review
	// started from. They only feed the account and the checkpoints' wall time.
	began    time.Time
	wallBase int64
	first    string
}

func reviewTools(t *tools.Tools) []any {
	return slices.Concat(core.ShellDefinitions(t, ToolNames), agent.AsAny(ReviewerToolDefinitions(SubmitReviewTool)))
}

// Review starts the review of a green pass (REV-1): the material and the conversation.
func (Independent) Review(ctx context.Context, in Input, env Env) (res Result, err error) {
	r := &run{in: in, env: env, began: time.Now(), first: in.Evidence.Pass.Tree, sess: Session{Usage: core.ZeroTokens()}}
	defer func() {
		res.Account = r.account(res, err)
		env.Event(map[string]any{
			"event":         "review_account",
			"review":        in.Number,
			"spend":         res.Account.Review,
			"attempt":       res.Account.Attempt,
			"share":         res.Account.Share,
			"repair_rounds": res.Account.RepairRounds,
			"effect":        res.Account.Effect,
		})
	}()
	env.Progress(fmt.Sprintf("kogen: reviewing (review %d)", in.Number))
	role := in.Intent.Role
	if err := designReferenceImageGateNative(in.Intent.Text, role); err != nil {
		return Result{}, err
	}
	pass := in.Evidence.Pass
	// Only the frozen caller diagnostic follows the authority message here, never the
	// builder's replay, progress or reasoning.
	diagnostic := in.Evidence.Diagnostic
	if nav := in.Intent.Plan; nav != "" {
		// A staged Build's reviewer is told the plan's position and that stage evidence is
		// historical: as its own leading message, so its instructions stay frozen.
		diagnostic = append(slices.Clone(diagnostic), map[string]any{"role": "user",
			"content": "Staged plan context for this independent review." + nav})
	}
	messages, err := reviewKnowledge(in.Candidate.Root)
	if err != nil {
		return Result{}, err
	}
	nativeTools := in.Tools.Native(ToolNames)
	tools := reviewTools(nativeTools)
	m, err := MaterialOf(in)
	if err != nil {
		return Result{}, err
	}
	if findings := committedIntentFindings(m.Files, in.Intent.Slug); len(findings) > 0 {
		findings, dropped := cutFindings(findings)
		base := pass
		r.pass, r.base = pass, &base
		r.sess = Session{Role: role, Usage: core.ZeroTokens(), Seen: pass.Tree, GreenTree: pass.Tree}
		res, _, err := r.evaluate(ctx, Verdict{Verdict: "changes", Findings: findings, Dropped: dropped}, pass.Tree)
		return res, err
	}
	// A review is a fresh conversation: the unfinished observations of an earlier review that
	// ended without a verdict are not carried into it (Env.Prepare; its archives stay in
	// custody).
	input, err := env.Prepare(pass.Tree, m, role, ReviewerInstructions(), tools, diagnostic)
	if err != nil {
		return Result{}, err
	}
	input = afterAuthority(input, messages)
	base := pass
	r.pass, r.base, r.tools, r.nativeTools = pass, &base, tools, nativeTools
	r.sess = Session{Role: role, Input: input, Usage: core.ZeroTokens(), Seen: pass.Tree, GreenTree: pass.Tree}
	return r.loop(ctx, nil, "")
}

func afterAuthority(opening []any, stableTexts []string) []any {
	messages := make([]any, len(stableTexts))
	for i, text := range stableTexts {
		messages[i] = map[string]any{"role": "user", "content": text}
	}
	at := min(1, len(opening))
	return slices.Concat(opening[:at], messages, opening[at:])
}

// Resume continues a saved review (LOOP-10): a request that was interrupted is sent again
// with the saved conversation; a verdict whose verification was interrupted is judged
// again; a blocked review (verdict changes) is reopened, not replayed.
func (Independent) Resume(ctx context.Context, in Input, env Env) (res Result, err error) {
	c := in.Checkpoint
	if c == nil {
		return Result{}, core.ResumeRefused("the saved review state cannot be read")
	}
	sess, err := DecodeSession(c.Session)
	if err != nil || c.Pass == nil {
		return Result{}, core.ResumeRefused("the saved review state cannot be read")
	}
	nativeTools := in.Tools.Native(ToolNames)
	tools := reviewTools(nativeTools)
	if len(sess.Tools) > 0 {
		tools = sess.Tools
	}
	r := &run{in: in, env: env, pass: *c.Pass, base: nativeResumeBase(*c, sess), sess: sess, tools: tools, nativeTools: nativeTools,
		began: time.Now(), wallBase: sess.WallMS, first: c.Pass.Tree}
	if c.Base != nil {
		r.first = c.Base.Tree
	}
	verdicts := c.Stage != route.StageReview
	if verdicts && (sess.Verdict == nil || sess.Tree == "") {
		return Result{}, core.ResumeRefused("the saved review state has no verdict")
	}
	defer func() { res.Account = r.account(res, err) }()
	switch {
	case c.Stage == route.StageReviewRetry:
		return r.retry(ctx)
	case c.Stage == route.StageReviewVerify && sess.Verdict.Verdict == "changes":
		// An explicit resume reopens the blocker, not its terminal verdict.
		record := core.ReviewRecord{N: in.Number, Verdict: "pending", Findings: core.NonNil(sess.Verdict.Findings), Tree: sess.Tree}
		if in.Last != nil {
			record = *in.Last
			record.Verdict = "pending"
		}
		if err := env.Reviewed(record); err != nil {
			return Result{}, err
		}
		if err := r.save(route.StageReviewRetry); err != nil {
			return Result{}, err
		}
		return r.retry(ctx)
	case c.Stage == route.StageReviewVerify:
		return r.loop(ctx, sess.Verdict, sess.Tree)
	}
	return r.loop(ctx, nil, "")
}

// nativeResumeBase is the green base of a native session continued from a checkpoint: the one
// the checkpoint records, else (written before it was recorded) the checkpoint's pass while the
// session has not repaired, else none.
func nativeResumeBase(c Checkpoint, sess Session) *verify.Pass {
	switch {
	case c.Base != nil:
		base := *c.Base
		return &base
	case !sess.Repaired && c.Pass != nil:
		base := *c.Pass
		return &base
	}
	return nil
}

// save checkpoints the review at stage.
func (r *run) save(stage string) error {
	if !r.began.IsZero() {
		r.sess.WallMS = r.wallMS()
	}
	raw, err := r.sess.Encode()
	if err != nil {
		return err
	}
	pass := r.pass
	return r.env.Save(Checkpoint{Stage: stage, Pass: &pass, Session: raw, Base: r.base})
}

// loop runs the reviewer's conversation, and judges each verdict, until the review approves
// or stops. A pending verdict (a review resumed while its verdict was being verified) is
// judged first.
func (r *run) loop(ctx context.Context, pending *Verdict, tree string) (Result, error) {
	if pending != nil {
		approved, again, err := r.evaluate(ctx, *pending, tree)
		if err != nil || !again {
			return approved, err
		}
	}
	return r.converse(ctx)
}

// retry is the explicit resume of a blocked review (REV-5): fresh verification of the
// candidate, then the original finding and the actual results go back to the same reviewer.
func (r *run) retry(ctx context.Context) (Result, error) {
	env := r.env
	verdict := r.sess.Verdict
	pass, err := env.Verify(ctx)
	if err != nil {
		record := core.ReviewRecord{N: r.in.Number, Verdict: verdict.Verdict, Findings: core.NonNil(verdict.Findings), Tree: r.sess.Tree}
		if r.sess.SyntheticBlock && len(r.sess.Attempts) > 0 {
			last := r.sess.Attempts[len(r.sess.Attempts)-1]
			record = core.ReviewRecord{N: r.in.Number, Verdict: last.Verdict, Findings: core.NonNil(last.Findings), Tree: last.Tree}
		}
		return Result{Record: record, Repairs: r.sess.RepairRounds}, err
	}
	// An explicit native reopen of the exact evidence-only working-budget stop gets one bounded
	// focused-check room: the saved verdict is changes whose only ground is unmet requirements
	// with evidence none, the working target was reached, no check ran or was refused, and the
	// fresh green pass is of the very tree the verdict judged. A room already granted for that
	// tree and requirement is never granted again, so a repeated resume is restricted at once.
	var granted []Requirement
	if !r.external && verdict.Verdict == "changes" && pass.Green && pass.Tree == r.sess.Tree && r.sess.Requests >= reviewWorkingBudget {
		state, _, err := r.focusState(pass.Tree)
		if err != nil {
			return Result{}, err
		}
		for _, q := range evidenceOnlyGround(state, verdict.Requirements, verdict.Findings) {
			if !slices.ContainsFunc(r.sess.FocusGranted, func(f FocusRequest) bool {
				return f.Tree == pass.Tree && identity(f.Requirement) == identity(q.Requirement)
			}) {
				r.sess.FocusGranted = append(r.sess.FocusGranted, FocusRequest{Tree: pass.Tree, Requirement: q.Requirement})
				granted = append(granted, q)
			}
		}
		if len(granted) > 0 {
			r.sess.FocusOpen = true
		}
	}
	attempts := append(slices.Clone(r.sess.Attempts), Submitted{
		Pass: r.pass.N, Tree: r.sess.Tree, Verdict: verdict.Verdict, Findings: verdict.Findings,
	})
	findings, err := core.EncodeJSON(core.NonNil(verdict.Findings))
	if err != nil {
		return Result{}, err
	}
	evidence := pass.Results()
	if !pass.Green {
		evidence = env.Feedback(pass, SubmitReviewTool)
	}
	if r.in.Evidence.BaselineFailing {
		evidence += "\n" + strings.Join(env.Comparison(), "\n")
	}
	feedback := "The caller explicitly resumed this blocked Build. Continue as the same independent\n" +
		"reviewer for targeted clearance or scoped repair, not a new whole-change critique.\n" +
		"The original blocking finding remains unresolved until your new explicit decision:\n" +
		string(findings) + "\n" +
		"Earlier green evidence and approval do not clear this blocker. Fresh verification:\n" +
		evidence + "\n" +
		"Use the actual results, including failures and unrun items. Do not infer an operator\n" +
		"explanation. Continue the focused diagnosis and repair as needed. Submit changes only with a concrete\n" +
		"reason you cannot repair the blocker, or approve after resolving it;\n" +
		"edits still require ordinary external exact verification before commit.\n"
	if len(granted) > 0 {
		var room strings.Builder
		room.WriteString("The working target is reached, but this reopen allows one focused check before your decision: the next request may run one focused shell check of the unresolved requirement on the current tree; cite its exact command in your verdict. After it, every request must answer with a verdict:\n")
		for _, q := range granted {
			room.WriteString("- " + q.Requirement + "\n")
		}
		feedback += room.String()
	}
	feedback += r.captureBlock(pass)
	delivery, _, err := deliverySection(r.in.Candidate, r.seenTree(), pass.Tree)
	if err != nil {
		return Result{}, err
	}
	feedback = delivery + feedback
	r.pass, r.checked = pass, true
	if pass.Green {
		r.sess.GreenTree = pass.Tree
	}
	r.sess = Session{
		Role: r.sess.Role, Usage: r.sess.Usage, Requests: r.sess.Requests, Attempts: attempts, Rejected: r.sess.Rejected, RejectedBase: r.sess.Rejected, NoTool: r.sess.NoTool, Restored: r.sess.Restored, ProseTurns: r.sess.ProseTurns, ForcedRequests: r.sess.ForcedRequests, ForcedAnswered: r.sess.ForcedAnswered, Reopened: true, Repaired: r.sess.Repaired, ReturnedRepair: r.sess.ReturnedRepair, Seen: pass.Tree, Refreshed: r.sess.Refreshed, GreenTree: r.sess.GreenTree, Probes: r.sess.Probes, ProbeRuns: r.sess.ProbeRuns, Listed: r.sess.Listed, FocusRequested: r.sess.FocusRequested, FocusGranted: r.sess.FocusGranted, FocusOpen: r.sess.FocusOpen, ToolEvidence: r.sess.ToolEvidence, ToolProgress: r.sess.ToolProgress, PendingRead: r.sess.PendingRead, PrevUnread: r.sess.PrevUnread, RepairRounds: r.sess.RepairRounds, FailureIdentities: r.sess.FailureIdentities, FailureStreak: r.sess.FailureStreak,
		Windows: r.sess.Windows, ResetUnread: r.sess.ResetUnread, Blockers: r.sess.Blockers, WallMS: r.sess.WallMS, OpenedImages: r.sess.OpenedImages,
		Input: slices.Concat(r.sess.Input, []any{map[string]any{"role": "user", "content": feedback}}),
	}
	return r.loop(ctx, nil, "")
}

// seenTree is the tree whose bytes the reviewer holds.
func (r *run) seenTree() string {
	if r.sess.Seen != "" {
		return r.sess.Seen
	}
	return r.pass.Tree
}

// greenTree is the latest green tree the review holds: the most recent green pass's tree.
// reopenBounded reports whether a focused-check room was granted for the tree the reviewer
// holds: after its one open request, every request of this reopen must answer with a verdict.
func (r *run) reopenBounded() bool {
	tree := r.seenTree()
	return slices.ContainsFunc(r.sess.FocusGranted, func(g FocusRequest) bool { return g.Tree == tree })
}

func (r *run) greenTree() string {
	if r.sess.GreenTree != "" {
		return r.sess.GreenTree
	}
	if r.base != nil {
		return r.base.Tree
	}
	return r.pass.Tree
}

// listedBlock is the text that returns the requirements of the accepted submissions of this
// review to the reviewer: a later approval must list each of them again. It is empty when no
// submission was accepted.
func (r *run) listedBlock() string {
	if len(r.sess.Listed) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nRequirements already listed in this review (your next approval must list each of them, with this text and with evidence on the current tree; cite a passed configured check by name with evidence \"check\" rather than re-running the full suite):")
	for _, l := range r.sess.Listed {
		b.WriteString("\n- " + strings.Join(strings.Fields(l), " "))
	}
	return b.String()
}

// deliverySection tells the reviewer that the candidate changed after its contents were
// delivered, with the diff against the seen tree, shown as the review source shows one. It is empty when the trees are equal.
// It also returns the changed paths it computed.
func deliverySection(c Candidate, seen, now string) (string, []string, error) {
	if seen == now {
		return "", nil, nil
	}
	paths, err := c.Repo.Changed(seen, now)
	if err != nil {
		return "", nil, err
	}
	_, diff, err := shownDiff(c.Repo, seen, now, false, paths...)
	if err != nil {
		return "", nil, err
	}
	return "Your verdict was not applied: the candidate changed after its contents were delivered to you, other than through your own Kogen tool calls: " +
		strings.Join(paths, ", ") + ".\nThe exact diff of these changes against the contents delivered to you:\n\n" +
		diff + "\n", paths, nil
}

// namedPaths lists at most five changed paths, then how many more there are.
func namedPaths(paths []string) string {
	const most = 5
	if len(paths) <= most {
		return strings.Join(paths, ", ")
	}
	return strings.Join(paths[:most], ", ") + fmt.Sprintf(", and %d more", len(paths)-most)
}

// evaluate judges a valid verdict on the candidate tree. A blocked review ends the Build.
// An approval binds the tree: when it is not the tree of a green pass, the changed contents
// are verified, and a pass that is not green on that very tree returns to the reviewer
// (again true) with targeted feedback. With a design reference an approval also returns when
// its comparison rows were not checked against the captures of the approved pass.
func (r *run) evaluate(ctx context.Context, verdict Verdict, tree string) (res Result, again bool, err error) {
	env := r.env
	n := r.in.Number
	r.sess.Verdict, r.sess.Tree = &verdict, tree
	r.sess.Blockers = append(r.sess.Blockers, blockerLines(verdict.Findings)...)
	if err := r.save(route.StageReviewVerify); err != nil {
		return Result{}, false, err
	}
	if err := env.BaselineIntact(); err != nil {
		return Result{}, false, err
	}
	findings := core.NonNil(verdict.Findings)
	review := core.ReviewRecord{N: n, Verdict: verdict.Verdict, Findings: findings, Tree: tree}
	if err := env.Reviewed(review); err != nil {
		return Result{}, false, err
	}
	attempts := append(slices.Clone(r.sess.Attempts), Submitted{Pass: r.pass.N, Tree: tree, Verdict: verdict.Verdict, Findings: findings})
	blocking := 0
	for _, f := range findings {
		if f["severity"] == "blocking" {
			blocking++
		}
	}
	env.Progress(fmt.Sprintf("kogen: review %d: %s, %d blocking", n, verdict.Verdict, blocking))
	file := map[string]any{
		"model": r.sess.Role.Model, "effort": r.sess.Role.Effort, "usage": r.sess.Usage,
		"verdict": verdict.Verdict, "findings": findings, "tree": tree, "attempts": attempts,
		"requirements": core.NonNil(verdict.Requirements),
	}
	var unverified []map[string]string
	if verdict.Verdict == "changes" && !r.external {
		for _, q := range verdict.Requirements {
			if !q.Met && q.Evidence == "none" {
				state, _, err := r.focusState(tree)
				if err != nil {
					return Result{}, false, err
				}
				unverified = append(unverified, map[string]string{"requirement": q.Requirement, "check": state})
			}
		}
		if len(unverified) > 0 {
			file["unverified"] = unverified
		}
	}
	if verdict.Dropped != nil {
		file["dropped"] = verdict.Dropped
	}
	if len(verdict.DesignReferences) > 0 {
		file["design_references"] = verdict.DesignReferences
	}
	if err := env.Write(File(n), r.withHistory(file)); err != nil {
		return Result{}, false, err
	}
	env.Event(map[string]any{
		"event": "review", "review": n, "attempt": len(attempts), "pass": r.pass.N, "tree": tree,
		"verdict": verdict.Verdict, "findings": findings,
	})

	returnRepair := false
	if verdict.Verdict == "changes" {
		if !r.sess.ReturnedRepair && tree != r.pass.Tree {
			screen, err := screenReviewGuidance(r.in.Intent.Text, r.in.Candidate.Root)
			if err != nil {
				return Result{}, false, err
			}
			returnRepair = screen != ""
		}
		if returnRepair {
			r.sess.ReturnedRepair = true
		} else {
			e := sys.Fail("candidate", "review_blocked",
				"the reviewer could not resolve a substantive blocker within the approved Intent; edits are left in place", 1)
			for _, line := range blockerLines(findings) {
				e.Lines = append(e.Lines, "review: "+line)
			}
			for _, u := range unverified {
				e.Lines = append(e.Lines, `review: unverified requirement "`+u["requirement"]+`": focused check `+u["check"])
			}
			return Result{Record: review, Pass: r.pass, Repairs: r.sess.RepairRounds, Environment: r.environment()}, false, e
		}
	}

	// An approval binds the seen tree: only an approval of the contents whose bytes reached the
	// reviewer can commit.
	seen := r.seenTree()
	final := r.pass
	verified := false
	if !r.pass.Green || tree != r.pass.Tree {
		pending := review
		pending.Verdict = "pending"
		if err := env.Reviewed(pending); err != nil {
			return Result{}, false, err
		}
		if !r.checked || tree != final.Tree {
			if final, err = env.Verify(ctx); err != nil {
				return Result{Record: review, Repairs: r.sess.RepairRounds}, false, err
			}
			r.checked, verified = true, true
		}
		if final.Green {
			r.sess.GreenTree = final.Tree
		}
	}
	// Rows count only for the pass they were checked against: none are checked on an edited tree,
	// and a verification run here has captures the reviewer has not compared.
	uncompared := len(designReferenceDeclarations(r.in.Intent.Text)) > 0 && (verified || len(verdict.DesignReferences) == 0)
	if !returnRepair && tree == seen && final.Green && final.Tree == tree && !uncompared {
		approved := review
		if err := env.Reviewed(approved); err != nil {
			return Result{}, false, err
		}
		for _, line := range verdict.AcceptedDifferences {
			env.Progress(fmt.Sprintf("kogen: review %d: %s", n, line))
		}
		return Result{Record: approved, Pass: final, Repairs: r.sess.RepairRounds, Environment: r.environment()}, false, nil
	}

	feedback, changed, err := deliverySection(r.in.Candidate, seen, final.Tree)
	if err != nil {
		return Result{}, false, err
	}
	if feedback != "" {
		env.Progress(fmt.Sprintf("kogen: review %d: the candidate changed after its contents were delivered (%s); returning the changes to the reviewer", n, namedPaths(changed)))
	}
	if final.Green {
		feedback += "The new tree passed checks but has not been reviewed. Inspect these changes and submit_review for the current contents; do not restart the whole critique."
		if len(final.Checks) > 0 {
			feedback += "\n\n# Check results of the final pass\n\n" + final.Results()
		}
	} else {
		env.Progress(fmt.Sprintf("kogen: review %d: final verification failed; continuing targeted repairs", n))
		feedback += "Final verification of your repairs failed. Fix these failures and regressions from your edits; do not restart a whole-change critique. If observed evidence demonstrates a protected fixture defect, use submit_review changes with the concrete protection boundary in cannot_repair and in a blocking finding at that protected path instead of a production workaround, including a test-facing hidden comment.\n" +
			env.Feedback(final, SubmitReviewTool)
	}
	feedback += r.captureBlock(final)
	feedback += r.listedBlock()
	r.sess.RepairRounds++
	ids := failureIdentities(final)
	if final.Green {
		r.sess.FailureIdentities, r.sess.FailureStreak = nil, 0
	} else {
		if r.sess.FailureStreak > 0 && slices.Equal(ids, r.sess.FailureIdentities) {
			r.sess.FailureStreak++
		} else {
			r.sess.FailureIdentities, r.sess.FailureStreak = ids, 1
		}
	}
	// The repair stops belong to the native reviewer; an external session is bounded by its
	// executor round cap alone.
	if !r.external && (r.sess.FailureStreak >= 3 || r.sess.RepairRounds >= 20) {
		reason := "repeated identical final failures"
		if r.sess.FailureStreak < 3 {
			reason = "repair round hard cap"
		}
		message := fmt.Sprintf("%s after %d repair rounds; current failing stage/items: %s", reason, r.sess.RepairRounds, strings.Join(ids, ", "))
		finding := map[string]any{"path": "", "line": 0, "severity": "blocking", "message": message}
		blocked := Verdict{Verdict: "changes", Findings: []map[string]any{finding}}
		r.pass = final
		r.sess.Verdict, r.sess.Tree, r.sess.Attempts = &blocked, final.Tree, attempts
		r.sess.Repaired = true
		r.sess.SyntheticBlock = true
		if err := r.save(route.StageReviewVerify); err != nil {
			return Result{}, false, err
		}
		if err := env.Repaired(); err != nil {
			return Result{}, false, err
		}
		record := core.ReviewRecord{N: n, Verdict: "changes", Findings: blocked.Findings, Tree: final.Tree}
		if err := env.Reviewed(record); err != nil {
			return Result{}, false, err
		}
		if err := env.Write(File(n), r.withHistory(map[string]any{"model": r.sess.Role.Model, "effort": r.sess.Role.Effort, "usage": r.sess.Usage, "verdict": "changes", "findings": blocked.Findings, "tree": final.Tree, "attempts": attempts, "requirements": core.NonNil(verdict.Requirements)})); err != nil {
			return Result{}, false, err
		}
		e := sys.Fail("candidate", "review_blocked", message, 1)
		e.Lines = append(e.Lines, "review: "+message, feedback)
		return Result{Record: record, Pass: final, Repairs: r.sess.RepairRounds, Environment: r.environment()}, false, e
	}
	r.pass = final
	r.sess = Session{
		Role: r.sess.Role, Usage: r.sess.Usage, Requests: r.sess.Requests, Attempts: attempts, Rejected: r.sess.Rejected, RejectedBase: r.sess.RejectedBase, NoTool: r.sess.NoTool, Restored: r.sess.Restored, ProseTurns: r.sess.ProseTurns, ForcedRequests: r.sess.ForcedRequests, ForcedAnswered: r.sess.ForcedAnswered, Reopened: r.sess.Reopened, Repaired: true, ReturnedRepair: r.sess.ReturnedRepair, Seen: final.Tree, Refreshed: r.sess.Refreshed, GreenTree: r.sess.GreenTree, Probes: r.sess.Probes, ProbeRuns: r.sess.ProbeRuns, Listed: r.sess.Listed, FocusRequested: r.sess.FocusRequested, FocusGranted: r.sess.FocusGranted, FocusOpen: r.sess.FocusOpen, ToolEvidence: r.sess.ToolEvidence, ToolProgress: r.sess.ToolProgress, PendingRead: r.sess.PendingRead, PrevUnread: r.sess.PrevUnread, RepairRounds: r.sess.RepairRounds, FailureIdentities: r.sess.FailureIdentities, FailureStreak: r.sess.FailureStreak,
		Windows: r.sess.Windows, ResetUnread: r.sess.ResetUnread, Blockers: r.sess.Blockers, WallMS: r.sess.WallMS, OpenedImages: r.sess.OpenedImages,
		Input: slices.Concat(r.sess.Input, []any{map[string]any{"role": "user", "content": feedback}}),
	}
	if err := r.save(route.StageReview); err != nil {
		return Result{}, false, err
	}
	if err := env.Repaired(); err != nil {
		return Result{}, false, err
	}
	return Result{}, true, nil
}

// environment is the review's Environment: nil without a restriction.
func (r *run) environment() *Environment {
	rs := r.in.Tools.Restriction
	if rs == nil {
		return nil
	}
	env := &Environment{ReviewerRestricted: true, Restriction: rs.Name, Limitations: []Limitation{}}
	for _, pr := range r.sess.ProbeRuns {
		if len(pr.Refused) > 0 {
			env.Limitations = append(env.Limitations, Limitation{Check: pr.Command, Refused: pr.Refused})
		}
	}
	return env
}

// withHistory keeps the observations alongside the requirements in the durable review record.
func (r *run) withHistory(record map[string]any) map[string]any {
	if len(r.sess.ProbeRuns) > 0 {
		record["probe_runs"] = r.sess.ProbeRuns
	}
	if env := r.environment(); env != nil {
		record["environment"] = env
	}
	return record
}

// failureIdentities uses the structured stages when available; Failing also carries
// stage-qualified identities in saved and caller-supplied verification evidence.
func failureIdentities(p verify.Pass) []string {
	var ids []string
	covered := map[string]bool{}
	add := func(name, identity string) { covered[name] = true; ids = append(ids, identity) }
	if p.Acceptance != nil && len(p.Acceptance.Problems) > 0 {
		add("acceptance", "acceptance")
	}
	if p.Model.Failed() {
		add("model", "model")
	}
	for _, m := range p.MaintainedModels {
		if m.Result.Failed() {
			add(m.Path, "model:"+m.Path)
		}
	}
	for _, c := range p.Setup {
		if c.Status != 0 {
			add(c.Name, "setup:"+c.Name)
		}
	}
	for _, c := range p.Checks {
		if c.Status != 0 {
			add(c.Name, "check:"+c.Name)
		}
	}
	for _, name := range p.Failing {
		if !covered[name] {
			ids = append(ids, name)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// converse is the reviewer's requests and tool calls until it submits a valid verdict. Two
// allowances, spent independently: a rejected submit_review is sent back with its problems once,
// and a prose-only turn is sent back with a reminder (the next request requires read_file
// while parts are unread, otherwise submit_review, where the route supports it) once per run
// of consecutive prose-only turns: a tool call since the last reminder restores it, up to
// noToolReminderCap reminders per review. Spending an
// allowance again ends this review without a verdict (run.invalidStop).
const reviewBudgetNotice = "Your review working budget is spent. " // Prefix of historical notices.

// reviewWorkingBudget is the working-request target. Beyond it, unanswered
// source gaps and repeated tool work without new evidence spend the existing
// rejection allowance; the count alone does not restrict tool choice.
const reviewWorkingBudget = 12

// noToolReminderCap is the most reminders a review gives for prose-only turns.
const noToolReminderCap = 3

func budgetNotice(input []any, notice string) []any {
	out := make([]any, 0, len(input)+1)
	for _, item := range input {
		m := asItem(item)
		text, _ := m["content"].(string)
		if m["role"] == "user" && isReadNotice(text) {
			continue
		}
		out = append(out, item)
	}
	if notice != "" {
		out = append(out, map[string]any{"role": "user", "content": notice})
	}
	return out
}

// pendingRead is the allowance state since the last delivered required part.
// A lost first batch can be queued once more after a ceiling refusal.
type pendingRead int

const (
	readQueued pendingRead = iota + 1
	readRetry
	readSpent
)

func deliveredParts(before, after []string) bool {
	remaining := make(map[string]bool, len(after))
	for _, p := range after {
		remaining[p] = true
	}
	for _, p := range before {
		if !remaining[p] {
			return true
		}
	}
	return false
}

func (r *run) converse(ctx context.Context) (Result, error) {
	env := r.env
	var result Result
	var resp *provider.Response
	var active []any
	var afterTarget, required bool
	var force string
	var before []string
	start := true
	request := func(ctx context.Context) (*provider.Response, []any, error) {
		if start {
			if err := r.save(route.StageReview); err != nil {
				return nil, nil, err
			}
			if err := env.Facts("reviewing"); err != nil {
				return nil, nil, err
			}
			start = false
		}
		afterTarget = r.sess.Requests >= reviewWorkingBudget
		focusOpen := r.sess.FocusOpen
		r.sess.Requests++
		if err := r.save(route.StageReview); err != nil {
			return nil, nil, err
		}
		force, before = "", nil
		notice := ""
		var projected []string
		if afterTarget || r.sess.Remind {
			var err error
			before, err = r.unread(completedInput(r.sess.Input))
			if err != nil {
				return nil, nil, err
			}
			before = slices.Clone(before)
			projected, err = r.unread(r.sess.Input)
			if err != nil {
				return nil, nil, err
			}
		}
		stalledRead := afterTarget && !r.sess.ToolProgress && len(projected) > 0 && !deliveredParts(before, projected)
		required = r.sess.Remind || stalledRead
		if stalledRead {
			notice = stalledReadNotice + reminderText(nil, projected)
		} else if afterTarget && len(projected) > 0 {
			// While required parts of this tree remain unread, every post-target request carries
			// the current unread inventory (a non-forcing notice), recomputed after delivery, so
			// the reviewer reads the parts still missing rather than a stale earlier list.
			notice = unreadNotice + reminderText(nil, projected)
		}
		// A reopened evidence-only stop gets one open request (its granted focused check); after
		// it every request must answer with a verdict. A repeated resume of the same granted tree
		// is restricted at once. Request count alone never forces a tool choice.
		reopenForce := ""
		if focusOpen {
			required, force, notice = false, "", ""
			if afterTarget && len(projected) > 0 {
				notice = unreadNotice + reminderText(nil, projected)
			}
		} else if r.reopenBounded() {
			required = true
			if provider.SupportsToolChoice(ProviderRole(r.sess.Role)) {
				reopenForce = SubmitReviewTool
			} else {
				notice = reviewBudgetNotice + reminderText(nil, nil)
			}
		}
		r.sess.Input = budgetNotice(r.sess.Input, notice)
		if required {
			tool := reminderTool(projected)
			if reopenForce != "" {
				tool = reopenForce
			}
			mode := "text_fallback"
			if provider.SupportsToolChoice(ProviderRole(r.sess.Role)) {
				mode = "api_forced"
				force = tool
			}
			env.Event(map[string]any{
				"event": "review_tool_choice", "review": r.in.Number, "tool": tool, "mode": mode,
				"unread": len(projected), "rejected_verdicts": r.sess.Rejected, "no_tool_reminders": r.sess.NoTool,
			})
		}
		send := func() (*provider.Response, []any, error) {
			requestSession := r.sess
			retain := func(input []any) (json.RawMessage, error) {
				sent := requestSession
				sent.Input = input
				return sent.Encode()
			}
			return env.Request(ctx, Request{
				Role: r.sess.Role, Instructions: ReviewerInstructions(),
				Input: r.sess.Input, Tools: r.tools, Retain: retain, ForceTool: force,
				Prefill: func(input []any) ([]any, error) {
					prepared, err := env.Prefill(r.sess.Role, ReviewerInstructions(), r.tools, input)
					if err != nil {
						return nil, err
					}
					if notice != "" {
						prepared = budgetNotice(prepared, notice)
					}
					return prepared, nil
				},
			})
		}
		var err error
		resp, active, err = send()
		if err != nil && refusesCeiling(err) {
			// The Env refused the whole conversation before sending: the reviewer resets its own
			// working context once and sends the request again (reset.go).
			event, progress, rerr := r.reset(err, &force, &notice, afterTarget && deliveredParts(before, projected))
			if rerr != nil {
				return nil, nil, rerr
			}
			if err := r.save(route.StageReview); err != nil {
				return nil, nil, err
			}
			env.Event(event)
			env.Progress(progress)
			required = r.sess.Remind || (notice != "" && !strings.HasPrefix(notice, unreadNotice))
			if focusOpen {
				required, force = false, ""
				if len(r.sess.ResetUnread) > 0 {
					notice = unreadNotice + reminderText(nil, r.sess.ResetUnread)
				}
			} else if r.reopenBounded() {
				required = true
				if provider.SupportsToolChoice(ProviderRole(r.sess.Role)) {
					force = SubmitReviewTool
				} else {
					notice = reviewBudgetNotice + reminderText(nil, nil)
				}
			}
			before = r.sess.ResetUnread
			resp, active, err = send()
		}
		return resp, active, err
	}
	check := func(ctx context.Context) ([]string, error) {
		var err error
		// The reminder request is over: ordinary tool choice again.
		r.sess.Remind = false
		// The granted reopen's one open request has been answered.
		r.sess.FocusOpen = false
		r.sess.Usage = r.sess.Usage.Plus(ResponseTokens(r.sess.Role, resp))
		if err := env.Track(); err != nil {
			return nil, err
		}
		input := slices.Concat(active, tools.Replay(resp.Items))
		var unread []string
		advanced := false
		if afterTarget {
			unread, err = r.unread(completedInput(input))
			if err != nil {
				return nil, err
			}
			advanced = deliveredParts(before, unread)
			if advanced {
				r.sess.PendingRead = 0
			} else if r.sess.PendingRead == readQueued {
				r.sess.PendingRead = readSpent
			}
		}
		calls := tools.Calls(resp.Items)
		if required {
			r.sess.ForcedRequests++
			if len(calls) > 0 {
				r.sess.ForcedAnswered++
			}
		}
		if len(calls) > 0 {
			if r.sess.NoTool >= 1 {
				r.sess.Restored = true
			}
		} else {
			r.sess.ProseTurns++
		}
		tl := r.nativeTools
		if tl == nil {
			tl = r.in.Tools.Native(ToolNames)
		}

		var outs []any
		var verdict *Verdict
		var problems []string
		focusExempt := false
		sourceOnly := 0
		toolProgress := false
		for i := range calls {
			call := calls[i]
			if err := env.Err(); err != nil {
				return nil, err
			}
			if err := env.Custody(); err != nil {
				return nil, err
			}
			if err := project.ValidateSource(r.in.Intent.Source); err != nil {
				return nil, err
			}
			if err := env.Boundary(slices.Concat(input, outs), nil); err != nil {
				return nil, err
			}
			switch {
			case verdict != nil:
				outs = append(outs, call.Output("ignored: the review already has a verdict"))
			case problems != nil && !slices.Contains(readOnlyTools, call.Name):
				// No verdict exists after a refusal: only reads run, any other call is made again.
				outs = append(outs, call.Output("not run: the submission was refused; make this call again in the next response"))
			case call.Name == SubmitReviewTool:
				args := call.Args()
				if _, request := args["refresh_verification"]; request {
					text, probs, err := r.refreshVerification(ctx, args)
					if err != nil {
						return nil, err
					}
					if probs != nil {
						problems = probs
						outs = append(outs, call.Output(tools.Cut("invalid verdict:\n"+strings.Join(probs, "\n"))))
					} else {
						toolProgress = true
						outs = append(outs, call.Output(text))
					}
					continue
				}
				beforeFocus := len(r.sess.FocusRequested)
				v, probs, missing, err := r.validateSubmission(args, input)
				sourceOnly = missing
				focusExempt = len(r.sess.FocusRequested) > beforeFocus
				if err != nil {
					return nil, err
				}
				if probs != nil {
					problems = probs
					outs = append(outs, call.Output(tools.Cut("invalid verdict:\n"+strings.Join(probs, "\n"))))
				} else {
					verdict = v
					outs = append(outs, call.Output("accepted"))
				}
			default:
				// The reviewer's own edits advance the seen tree: only write_file, edit_file and shell, and
				// only when the tree before the call was the seen tree.
				edits := call.Name == "write_file" || call.Name == "edit_file" || call.Name == "shell"
				before := ""
				if edits {
					if before, err = candidateTree(r.in.Candidate); err != nil {
						return nil, err
					}
				}
				out, err := tl.Call(call)
				if err != nil {
					return nil, err
				}
				if call.Name == "view_image" && out.Typed() {
					if p, _ := call.Args()["path"].(string); p != "" {
						if norm, ok := normalizeRepoPath(r.in.Candidate.Root, p); ok && !slices.Contains(r.sess.OpenedImages, norm) {
							r.sess.OpenedImages = append(r.sess.OpenedImages, norm)
						}
					}
				}
				// Compare the tool result before attaching unique probe metadata.
				evidence := out.Cut().Value()
				tree := r.seenTree()
				command, _ := call.Args()["command"].(string)
				probe := call.Name == "shell" && command != ""
				if probe {
					r.sess.Probes = append(r.sess.Probes, command)
				}
				if edits {
					after, err := candidateTree(r.in.Candidate)
					if err != nil {
						return nil, err
					}
					tree = after
					if probe {
						pr := ProbeRun{
							Ref:     "probe-" + strconv.Itoa(len(r.sess.ProbeRuns)+1),
							Command: command, Status: exitStatus(out.Text), Tree: after,
						}
						if rs := r.in.Tools.Restriction; rs != nil && rs.Refused != nil {
							pr.Refused = rs.Refused(call)
						}
						r.sess.ProbeRuns = append(r.sess.ProbeRuns, pr)
						evidence = []any{evidence, pr.Refused}
						out.Text = probeResult(pr, out.Text)
					}
					if before == r.seenTree() {
						r.sess.Seen = after
						if after != before {
							if err := r.save(route.StageReview); err != nil {
								return nil, err
							}
						}
					}
				}
				result := out.Cut()
				if event := tools.ReadEvent(call, result, "review"); event != nil {
					env.Event(event)
				}
				event := map[string]any{
					"event": "review_tool_call", "name": call.Name,
					"arguments": provider.Fingerprint(call.Arguments), "result": provider.Fingerprint(result.Value()),
				}
				for k, v := range r.in.Tools.Record(call, result) {
					event[k] = v
				}
				env.Event(event)
				done := &Done{Call: call.Item, Result: result.Value()}
				if err := env.Boundary(slices.Concat(input, outs), done); err != nil {
					return nil, err
				}
				if call.Name == "shell" {
					if err := env.BaselineIntact(); err != nil {
						return nil, err
					}
				}
				outs = append(outs, call.Output(result))
				key := provider.Fingerprint([]any{tree, call.Name, call.Args(), evidence}).SHA256
				if !r.sess.ToolEvidence[key] {
					if r.sess.ToolEvidence == nil {
						r.sess.ToolEvidence = make(map[string]bool)
					}
					r.sess.ToolEvidence[key] = true
					toolProgress = true
				}
			}
		}
		// Beyond the working target, new evidence or actual source delivery keeps
		// ordinary tools available. Repetition spends the existing allowance.
		r.sess.ToolProgress = toolProgress || advanced
		ordinary := afterTarget && len(calls) > 0 && verdict == nil && problems == nil
		waiting := ordinary && len(unread) > 0
		stalled := ordinary && len(unread) == 0 && !r.sess.ToolProgress
		const stallReason = "Review stalled: tool calls repeated without new evidence or candidate changes. Run a new focused check or make a scoped repair; submit changes only if you can name the concrete reason repair cannot proceed."
		if stalled {
			problems = []string{stallReason}
			outs = append(outs, map[string]any{"role": "user", "content": stallReason})
		}
		if waiting {
			problems = []string{fmt.Sprintf("%d pinned part(s) unread; read them before a verdict; no reading progress", len(unread))}
		}
		input = slices.Concat(input, outs)
		if len(calls) == 0 {
			problems = []string{"the review ended without calling submit_review"}
			if force != "" {
				// The route was told to call a tool (read_file or submit_review) and answered with text only: a fault of
				// the provider, not unread-part progress. It is only a no-tool turn for the allowance.
				env.Event(map[string]any{
					"event": "provider_fault", "fault": "forced_tool_not_called", "review": r.in.Number, "tool": force,
					"mode": "api_forced", "route": r.sess.Role.Provider, "model": r.sess.Role.Model,
				})
			}
		}

		exempt := false
		if afterTarget {
			if waiting || sourceOnly > 0 || len(calls) == 0 {
				exempt = advanced
				if !exempt && len(outs) > 0 && (r.sess.PendingRead == 0 || r.sess.PendingRead == readRetry) {
					// Query the inventory as if the queued outputs made it to a
					// response. The marker is not sent, saved or used for validation.
					projected, err := r.unread(slices.Concat(input, []any{map[string]any{"role": "assistant"}}))
					if err != nil {
						return nil, err
					}
					if deliveredParts(unread, projected) {
						exempt = true
						if r.sess.PendingRead == readRetry {
							r.sess.PendingRead = readSpent
						} else {
							r.sess.PendingRead = readQueued
						}
					}
				}
				// Keep the first post-target chance to retrieve source and allow new diagnosis.
				exempt = exempt || waiting && (r.sess.PrevUnread == 0 || toolProgress)
			}
			if waiting || advanced || sourceOnly > 0 {
				r.sess.PrevUnread = len(unread)
			}
		} else if sourceOnly > 0 {
			exempt = r.sess.PrevUnread > 0 && sourceOnly < r.sess.PrevUnread
			r.sess.PrevUnread = sourceOnly
		}
		switch {
		case problems != nil && focusExempt:
			// A focused-check request does not consume the rejected verdict allowance.
		case problems != nil && exempt:
			// Required-source delivery (or its bounded opportunity) spends neither allowance.
			r.allowance("unread_progress_exempt", nil)
		case problems != nil && len(calls) == 0:
			if r.sess.NoTool >= 1 && !r.sess.Restored {
				return nil, r.invalidStop(problems, "no_tool_reminder_exhausted", force != "")
			}
			if r.sess.NoTool >= noToolReminderCap {
				return nil, r.invalidStop(problems, "no_tool_reminder_cap", force != "")
			}
			var unread []string
			if !r.external {
				var err error
				if unread, err = r.unread(input); err != nil {
					return nil, err
				}
			}
			input = append(input, map[string]any{"role": "user", "content": reminderText(problems, unread)})
			r.sess.NoTool++
			r.sess.Restored = false
			r.sess.Remind = true
			r.allowance("no_tool_turn", nil)
		case problems != nil:
			r.sess.Rejected++
			if r.sess.Rejected-r.sess.RejectedBase > rejectedVerdictCap {
				r.rejectedLine(problems)
				stop := r.invalidStop(problems, "rejected_verdict_exhausted", false)
				if stalled || waiting {
					// Keep the exact diagnosis and the current conversation for Resume.
					if waiting {
						input = append(input, map[string]any{"role": "user", "content": problems[0]})
					}
					r.sess.Input = input
					if err := r.save(route.StageReview); err != nil {
						return nil, err
					}
					stop.Lines = append(stop.Lines, problems...)
				}
				return nil, stop
			}
			r.allowance("rejected_verdict", problems)
		case verdict != nil:
			r.sess.Input = input
			if !r.external {
				if err := env.Delivered(input); err != nil {
					return nil, err
				}
			}
			tree, err := candidateTree(r.in.Candidate)
			if err != nil {
				return nil, err
			}
			result, start, err = r.evaluate(ctx, *verdict, tree)
			if err != nil || !start {
				return nil, err
			}
			return []string{lastUserContent(r.sess.Input)}, nil
		}
		if problems == nil {
			problems = []string{"Call submit_review when the scoped review and repairs are complete"}
		}
		r.sess.Input = input
		return problems, nil
	}
	err := r.reviewGoal(ctx, request, check)
	if err != nil && result.Record.Verdict == "" {
		result.Invalid, result.Environment = r.invalid, r.environment()
	}
	return result, err
}

// refreshVerification handles a submit_review call that carries refresh_verification: the
// reviewer's one request for a fresh verification of the candidate it repaired in scope. It is
// a request, not a verdict: it returns the nonterminal tool result of the fresh pass, or the
// problems of a refused request (the existing refused-submission path). An accepted request is
// marked used and checkpointed before Env.Verify runs, so a resume cannot run it again; a pass
// that measured the requested tree becomes the pass under review, one of another tree is
// reported with its measured results and not adopted. The returned result is already cut; the
// captures that follow it are not.
func (r *run) refreshVerification(ctx context.Context, args map[string]any) (string, []string, error) {
	refuse := func(line string) (string, []string, error) {
		return "", []string{"refresh_verification refused: " + line}, nil
	}
	if v, ok := args["refresh_verification"].(bool); !ok || !v {
		return refuse("it must be the boolean true")
	}
	for _, key := range []string{"verdict", "findings", "requirements", "cannot_repair", "design_references"} {
		if _, present := args[key]; present {
			return refuse("it is a request, not a verdict; submit it without verdict, findings or requirements")
		}
	}
	if r.sess.Refreshed {
		return refuse("this review already used its one fresh verification")
	}
	current, err := candidateTree(r.in.Candidate)
	if err != nil {
		return "", nil, err
	}
	seen := r.seenTree()
	if current != seen {
		delivery, _, err := deliverySection(r.in.Candidate, seen, current)
		if err != nil {
			return "", nil, err
		}
		return refuse(delivery)
	}
	if current == r.greenTree() {
		return refuse("the current tree is the latest green tree")
	}
	if err := r.env.BaselineIntact(); err != nil {
		return "", nil, err
	}
	r.sess.Refreshed = true
	if err := r.save(route.StageReview); err != nil {
		return "", nil, err
	}
	pass, err := r.env.Verify(ctx)
	if err != nil {
		return "", nil, err
	}
	results := pass.Results()
	if !pass.Green {
		results = r.env.Feedback(pass, SubmitReviewTool)
	}
	if pass.Tree != current {
		delivery, _, err := deliverySection(r.in.Candidate, seen, pass.Tree)
		if err != nil {
			return "", nil, err
		}
		return tools.Cut("refresh_verification: the candidate changed while it was verified: the verification measured tree "+pass.Tree+
			", not the requested tree "+current+"; its results are not applied to your candidate.\n"+results+"\n"+delivery) + r.captureBlock(pass), nil, nil
	}
	r.pass, r.checked = pass, true
	if pass.Green {
		r.sess.GreenTree = pass.Tree
	}
	state := "not green"
	if pass.Green {
		state = "green"
	}
	return tools.Cut("refresh_verification: verified tree "+pass.Tree+": "+state+"\n"+results) + r.captureBlock(pass), nil, nil
}

// validate checks a submit_review call (REV-4): a verdict approve or changes with findings
// {path, line, severity, message}; every path names a file inside the checkout root or of the
// start HEAD and is recorded clean; changes has a blocking finding, approve none; and an approval has read all pinned source
// parts. It returns the verdict, or the problems to send back.
func (r *run) validate(args map[string]any, input []any) (*Verdict, []string, error) {
	v, problems, _, err := r.validateSubmission(args, input)
	return v, problems, err
}

// validateSubmission also reports the unread count when missing source is the only
// refusal. The allowance decision does not infer validation state from feedback text.
func (r *run) validateSubmission(args map[string]any, input []any) (*Verdict, []string, int, error) {
	verdict, _ := args["verdict"].(string)
	list, isList := args["findings"].([]any)
	if _, present := args["findings"]; !present && verdict == "approve" {
		// The schema leaves findings optional, so a model with nothing to report omits it.
		list, isList = []any{}, true
	}
	if (verdict != "approve" && verdict != "changes") || !isList {
		// Report only JSON types, never submitted contents.
		kind := func(field string) string {
			value, present := args[field]
			if !present {
				return "missing"
			}
			switch value.(type) {
			case nil:
				return "null"
			case string:
				return "a string"
			case bool:
				return "a boolean"
			case []any:
				return "an array"
			case map[string]any:
				return "an object"
			default:
				return "a number"
			}
		}
		var details []string
		if verdict != "approve" && verdict != "changes" {
			typ := kind("verdict")
			if typ == "a string" {
				typ += " with an unsupported value"
			}
			details = append(details, "verdict must be approve or changes but was "+typ)
		}
		if !isList {
			details = append(details, "findings must be a JSON array of objects but was "+kind("findings"))
		}
		return nil, []string{"submit_review needs verdict (approve or changes) and a findings list; " + strings.Join(details, "; ") + ". A valid example: " + submitExample(verdict)}, 0, nil
	}
	var problems []string
	var findings []map[string]any
	var blocking []string
	var notes []string
	const findingGeneric = "each finding needs path (string), line (integer), severity (blocking or note) and message"
	named := false
	for i, item := range list {
		f, _ := item.(map[string]any)
		path, pathOK := f["path"].(string)
		line, lineOK := reviewInteger(f["line"])
		severity, _ := f["severity"].(string)
		message, messageOK := f["message"].(string)
		if f != nil && f["severity"] == "blocking" {
			location := fmt.Sprintf("finding %d", i+1)
			if pathOK && lineOK {
				location = fmt.Sprintf("%s:%d", path, line)
			}
			blocking = append(blocking, location)
		}
		if severity == "note" {
			location := fmt.Sprintf("finding %d", i+1)
			if pathOK && strings.TrimSpace(path) != "" && lineOK {
				location = fmt.Sprintf("%s:%d", path, line)
			}
			notes = append(notes, location)
		}
		if f == nil || !pathOK || !lineOK || (severity != "blocking" && severity != "note") || !messageOK {
			if !named {
				named = true
				var lead string
				switch {
				case f == nil:
					lead = fmt.Sprintf("finding %d must be a JSON object", i+1)
				case !pathOK:
					lead = fmt.Sprintf("finding %d: path must be a string", i+1)
				case !lineOK:
					lead = fmt.Sprintf("finding %d: line must be an integer", i+1)
				case severity != "blocking" && severity != "note":
					lead = fmt.Sprintf("finding %d: severity must be blocking or note", i+1)
				default:
					lead = fmt.Sprintf("finding %d: message must be a string", i+1)
				}
				problems = append(problems, lead+"; "+findingGeneric)
			}
			continue
		}
		if strings.TrimSpace(path) == "" {
			problems = append(problems, fmt.Sprintf("finding %d: path is empty", i+1))
			continue
		}
		clean, ok := r.findingPath(path)
		if !ok {
			problems = append(problems, path+" is not a file of the repository"+r.pathHint(path))
			continue
		}
		if line < 1 {
			problems = append(problems, path+": line must be 1 or more")
			continue
		}
		if strings.TrimSpace(message) == "" {
			problems = append(problems, fmt.Sprintf("%s:%d: message is empty", path, line))
			continue
		}
		if data, err := os.ReadFile(filepath.Join(r.in.Candidate.Root, filepath.FromSlash(clean))); err == nil {
			lines := bytes.Count(data, []byte("\n"))
			if len(data) > 0 && data[len(data)-1] != '\n' {
				lines++
			}
			if line > int64(lines) {
				problems = append(problems, fmt.Sprintf("%s:%d: line is past the end of the file, which has %d lines", path, line, lines))
				continue
			}
		}
		recorded := maps.Clone(f)
		recorded["path"] = clean
		findings = append(findings, recorded)
	}
	switch {
	case verdict == "changes" && len(blocking) == 0:
		problem := changesWithoutBlockingPrefix
		if len(notes) > 0 {
			problem += ". Note findings: " + strings.Join(notes, ", ") + ". Raise one of them to severity blocking, or submit an approve verdict"
		} else {
			problem += ". Add a finding with severity blocking, or submit an approve verdict"
		}
		problems = append(problems, problem)
	case verdict == "approve" && len(blocking) > 0:
		problems = append(problems, "an approve verdict cannot have blocking findings: "+strings.Join(blocking, ", ")+". Set the blocking findings to severity note, or submit a changes verdict with at least one blocking finding")
	}
	findings = collapseFindings(findings)
	requirements, reqProblems, err := r.requirements(args, verdict, findings, input)
	if err != nil {
		return nil, nil, 0, err
	}
	problems = append(problems, reqProblems...)
	designRefs, accepted, designProblems, err := r.designReferences(args, verdict, input)
	if err != nil {
		return nil, nil, 0, err
	}
	problems = append(problems, designProblems...)
	if !r.external {
		unread, err := r.unread(input)
		if err != nil {
			return nil, nil, 0, err
		}
		if len(unread) > 0 {
			sourceOnly := 0
			if len(problems) == 0 {
				sourceOnly = len(unread)
			}
			paths := strings.Join(unread[:min(maxReminderParts, len(unread))], ", ")
			if verdict == "approve" {
				problems = append(problems, fmt.Sprintf("Read all pinned source evidence before approving: %d unread part(s); use read_file on %s", len(unread), paths))
			} else {
				problems = append(problems, fmt.Sprintf("%d pinned part(s) unread; read them before a verdict; incomplete delivery is not a candidate defect; use read_file on %s", len(unread), paths))
			}
			return nil, problems, sourceOnly, nil
		}
	}
	if problems != nil {
		return nil, problems, 0, nil
	}
	if verdict == "changes" && !r.external {
		state, tree, err := r.focusState("")
		if err != nil {
			return nil, nil, 0, err
		}
		for _, q := range evidenceOnlyGround(state, requirements, findings) {
			if !slices.ContainsFunc(r.sess.FocusRequested, func(f FocusRequest) bool { return f.Tree == tree && identity(f.Requirement) == identity(q.Requirement) }) {
				r.sess.FocusRequested = append(r.sess.FocusRequested, FocusRequest{Tree: tree, Requirement: q.Requirement})
				problems = append(problems, `requirement "`+q.Requirement+`" has no evidence, and that is the only ground of this changes verdict: no focused check of the candidate has run in this review and no tool or environment limitation is recorded. A missing check is unverified, not a defect of the candidate. Run one focused check of this requirement with shell on the current tree and cite its exact command, or, when it cannot safely run here, submit changes with cannot_repair and a blocking finding that states the concrete reason it cannot run`)
			}
		}
		if len(problems) > 0 {
			return nil, problems, 0, nil
		}
	}
	findings, dropped := cutFindings(findings)
	var reason string
	if !r.external {
		provided, present := args["cannot_repair"]
		if verdict == "approve" && present {
			return nil, []string{"cannot_repair belongs only on a changes verdict"}, 0, nil
		}
		if verdict == "changes" {
			text, _ := provided.(string)
			reason = strings.TrimSpace(text)
			if reason == "" {
				return nil, []string{"Findings alone do not stop native Review. Repair supported defects within the approved Intent using the review tools. If repair cannot proceed, supply the concrete reason in cannot_repair and include it in a blocking path/line finding."}, 0, nil
			}
			lowered := strings.ToLower(reason)
			if !slices.ContainsFunc(findings, func(f map[string]any) bool {
				message, _ := f["message"].(string)
				return f["severity"] == "blocking" && strings.Contains(strings.ToLower(message), lowered)
			}) {
				return nil, []string{"The cannot_repair reason must be included in a blocking finding: put the same concrete reason in the message of a blocking path/line finding."}, 0, nil
			}
		}
	}
	for _, q := range requirements {
		if !slices.ContainsFunc(r.sess.Listed, func(l string) bool { return identity(l) == identity(q.Requirement) }) {
			r.sess.Listed = append(r.sess.Listed, q.Requirement)
		}
	}
	return &Verdict{Verdict: verdict, CannotRepair: reason, Findings: findings, Dropped: dropped, Requirements: requirements, DesignReferences: designRefs, AcceptedDifferences: accepted}, nil, 0, nil
}

// collapseFindings keeps the first of each group of findings with the same path, line, severity
// and message (compared after trimming whitespace), in submitted order.
func collapseFindings(findings []map[string]any) []map[string]any {
	type key struct {
		path, line, severity, message string
	}
	seen := map[key]bool{}
	var kept []map[string]any
	for _, f := range findings {
		line := fmt.Sprint(f["line"])
		if n, ok := f["line"].(json.Number); ok {
			if v, err := n.Int64(); err == nil {
				line = strconv.FormatInt(v, 10)
			}
		}
		path, _ := f["path"].(string)
		severity, _ := f["severity"].(string)
		message, _ := f["message"].(string)
		k := key{path, line, severity, strings.TrimSpace(message)}
		if seen[k] {
			continue
		}
		seen[k] = true
		kept = append(kept, f)
	}
	return kept
}

// cutFindings keeps the first maxFindings findings of each severity, in order, and reports how
// many of each it dropped (nil when none).
func cutFindings(findings []map[string]any) ([]map[string]any, *Dropped) {
	var kept []map[string]any
	var dropped Dropped
	blocking, note := 0, 0
	for _, f := range findings {
		count, lost := &note, &dropped.Note
		if f["severity"] == "blocking" {
			count, lost = &blocking, &dropped.Blocking
		}
		if *count >= maxFindings {
			*lost++
			continue
		}
		*count++
		kept = append(kept, f)
	}
	if dropped == (Dropped{}) {
		return kept, nil
	}
	return kept, &dropped
}

// findingPath reports the clean slash form of a finding's path when it names a file inside the
// checkout root or a file of the start commit. A path that is absolute, climbs out of the root or
// resolves through a link outside it is refused without opening the file.
func (r *run) findingPath(path string) (string, bool) {
	if filepath.IsAbs(path) {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	root := r.in.Candidate.Root
	full := filepath.Join(root, filepath.FromSlash(clean))
	if _, err := os.Lstat(full); err == nil {
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			return "", false
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", false
		}
		rel, err := filepath.Rel(resolvedRoot, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		if st, err := os.Stat(resolved); err == nil && st.Mode().IsRegular() {
			return clean, true
		}
	}
	return clean, inStart(r.in.Candidate, clean)
}

// pathHint is the hint appended to the refusal of a finding path that is not a file of the
// repository: "; did you mean MATCH" when exactly one path of the catalog of changed paths is a
// path suffix of the cited path or has it as a path suffix (whole components, after cleaning the
// cited path), otherwise "". It reads no catalog for a path that is absolute, leaves the root or
// exists in the checkout, and gives no hint when the catalog cannot be read.
func (r *run) pathHint(path string) string {
	if filepath.IsAbs(path) {
		return ""
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	if _, err := os.Lstat(filepath.Join(r.in.Candidate.Root, filepath.FromSlash(clean))); err == nil {
		return ""
	}
	set, err := MaterialOf(r.in)
	if err != nil {
		return ""
	}
	suffix := func(whole, tail string) bool { return whole == tail || strings.HasSuffix(whole, "/"+tail) }
	match := ""
	for _, f := range set.Files {
		p, _ := f["path"].(string)
		if p == "" || !suffix(clean, p) && !suffix(p, clean) {
			continue
		}
		if match != "" && match != p {
			return ""
		}
		match = p
	}
	if match == "" {
		return ""
	}
	return "; did you mean " + match
}

// requirementSuffix ends the problems of evidence that cannot be established here.
const requirementSuffix = "cite a probe you ran with shell on the current tree that exercises the requirement, or, when nothing can verify it here, submit changes with a blocking finding that quotes the requirement and says its verification could not run"

// requirements checks a submission's requirements: absent or null is none; otherwise an array of
// {requirement, evidence, ref, met}. An approval needs evidence for every entry that shows it met:
// a probe the native reviewer cites must have run in this review, on the current tree, succeeded
// and named a file or directory of the candidate, and an acceptance scenario must have passed in
// the pass under review of the current tree (acceptance has the one exception, for an external
// reviewer that changed the tree); an approval keeps every requirement an earlier
// submission of this review listed. It does not change Session.Listed: validate appends the
// stored text of each requirement to it only when it accepts the submission. A changes verdict quotes each unmet requirement in a blocking
// finding. A requirement is identified by its text without leading and trailing whitespace, each
// run of whitespace as one space and letter case ignored: entries are grouped by identity and
// merged into one stored requirement (the first spelling the review listed is the stored text);
// met false wins, the stored evidence and ref are those of an unmet entry, and the quote check
// matches under the same identity. An approval also carries, for every locked copy obligation
// the approved Intent declares (a kogen-locked-copy block), a row of its identity whose rendered
// observation records the declared surface, copy, role and name exactly as strings; the retained
// row keeps the first submitted rendered object whole, never facts combined across rows.
func (r *run) requirements(args map[string]any, verdict string, findings []map[string]any, input []any) ([]Requirement, []string, error) {
	raw, present := args["requirements"]
	if !present || raw == nil {
		return nil, append(missing(verdict, r.sess.Listed, nil), lockedCopyProblems(verdict, r.in.Intent.Text, nil)...), nil
	}
	const shapeText = "requirements must be a JSON array of objects with requirement (a non-empty string), evidence (test, acceptance, check, probe or none), ref (a string, non-empty unless evidence is none) and met (a boolean)"
	shape := []string{shapeText}
	list, ok := raw.([]any)
	if !ok {
		return nil, shape, nil
	}
	var out []Requirement
	locks := lockedCopyDeclarations(r.in.Intent.Text)
	for i, item := range list {
		m, _ := item.(map[string]any)
		text, textOK := m["requirement"].(string)
		evidence, _ := m["evidence"].(string)
		ref, refOK := m["ref"].(string)
		met, metOK := m["met"].(bool)
		known := evidence == "test" || evidence == "acceptance" || evidence == "check" || evidence == "probe" || evidence == "none"
		// The first bad row is named by its 1-based position with its first wrong field; no
		// submitted value is repeated.
		why := ""
		switch {
		case m == nil:
			why = "a row must be a JSON object"
		case !textOK || strings.TrimSpace(text) == "":
			why = "requirement must be a non-empty string"
		case !known:
			why = "evidence must be test, acceptance, check, probe or none"
		case !refOK:
			why = "ref must be a string, and a ref is required unless evidence is none"
		case strings.TrimSpace(ref) == "" && evidence != "none":
			why = "a ref is required unless evidence is none"
		case !metOK:
			why = "met must be a boolean"
		}
		if why != "" {
			return nil, []string{fmt.Sprintf("requirements row %d: %s; %s", i+1, why, shapeText)}, nil
		}
		var rendered map[string]any
		for _, lock := range locks {
			if identity(lock.Requirement) == identity(text) {
				rendered, _ = m["rendered"].(map[string]any)
				break
			}
		}
		out = append(out, Requirement{Requirement: text, Evidence: evidence, Ref: ref, Met: met, Rendered: rendered})
	}
	listed := r.sess.Listed
	var groups []Requirement
	index := map[string]int{}
	for _, q := range out {
		id := identity(q.Requirement)
		i, seen := index[id]
		if !seen {
			text := q.Requirement
			if at := slices.IndexFunc(listed, func(l string) bool { return identity(l) == id }); at >= 0 {
				text = listed[at]
			}
			index[id] = len(groups)
			groups = append(groups, Requirement{Requirement: text, Evidence: q.Evidence, Ref: q.Ref, Met: q.Met, Rendered: q.Rendered})
			continue
		}
		// A requirement listed more than once is merged into one stored requirement: met false
		// wins, and the stored evidence and ref are those of the first unmet entry.
		if g := &groups[i]; !q.Met {
			if g.Met {
				g.Evidence, g.Ref, g.Rendered = q.Evidence, q.Ref, q.Rendered
			}
			g.Met = false
		}
	}
	e := &evidenceCheck{r: r}
	var problems []string
	for _, q := range groups {
		quoted := "requirement \"" + q.Requirement + "\""
		switch {
		case verdict == "approve" && !q.Met:
			problems = append(problems, quoted+" is not met: repair it, or submit changes with a blocking finding that quotes it")
		case verdict == "approve" && q.Evidence == "none":
			problems = append(problems, quoted+" has no evidence: probe it with shell against the candidate before the verdict")
		case verdict == "changes" && !q.Met && !quotes(findings, q.Requirement):
			problems = append(problems, quoted+" is not met: a changes verdict needs a blocking finding whose message quotes it")
		case verdict == "approve" && q.Evidence == "probe" && !r.external:
			problem, err := e.probe(quoted, q.Ref, input)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				problems = append(problems, problem)
			}
		case verdict == "approve" && q.Evidence == "acceptance":
			problem, err := e.acceptance(quoted, q.Ref)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				problems = append(problems, problem)
			}
		case verdict == "approve" && q.Evidence == "check":
			problem, err := e.check(quoted, q.Ref)
			if err != nil {
				return nil, nil, err
			}
			if problem != "" {
				problems = append(problems, problem)
			}
		}
	}
	return groups, append(append(problems, missing(verdict, listed, index)...), lockedCopyProblems(verdict, r.in.Intent.Text, groups)...), nil
}

// identity is what makes two requirement texts the same requirement: the text without leading and
// trailing whitespace, each run of whitespace as one space, and letter case ignored.
func identity(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// missing lists, for an approval, the requirements an earlier submission listed whose identity is
// not in kept.
func missing(verdict string, listed []string, kept map[string]int) []string {
	if verdict != "approve" {
		return nil
	}
	var problems []string
	for _, text := range listed {
		if _, ok := kept[identity(text)]; !ok {
			problems = append(problems, "requirement \""+text+"\" was listed by an earlier submission of this review and is missing: keep every requirement in requirements, with evidence observed on the current tree")
		}
	}
	return problems
}

// evidenceCheck judges requirement evidence against the current tree, computed once and only
// when a check needs it.
type evidenceCheck struct {
	r     *run
	tree  string
	files []string
	read  bool
}

func (e *evidenceCheck) current() (string, error) {
	if !e.read {
		tree, err := candidateTree(e.r.in.Candidate)
		if err != nil {
			return "", err
		}
		e.tree, e.read = tree, true
	}
	return e.tree, nil
}

// evidenceOnlyGround are the unmet requirements of a changes verdict whose only ground is
// requirements with no evidence: the recorded focused-check state is unavailable, every unmet
// requirement has evidence none and every blocking finding quotes an unmet requirement. It is
// nil when the verdict has any other ground (a substantive finding, an unmet requirement cited
// with evidence, or a check that ran or was refused).
func evidenceOnlyGround(state string, requirements []Requirement, findings []map[string]any) []Requirement {
	if state != "unavailable" {
		return nil
	}
	var unmet []Requirement
	for _, q := range requirements {
		if !q.Met {
			if q.Evidence != "none" {
				return nil
			}
			unmet = append(unmet, q)
		}
	}
	if len(unmet) == 0 {
		return nil
	}
	for _, f := range findings {
		if f["severity"] != "blocking" {
			continue
		}
		quoted := false
		for _, q := range unmet {
			if quotes([]map[string]any{f}, q.Requirement) {
				quoted = true
				break
			}
		}
		if !quoted {
			return nil
		}
	}
	return unmet
}

// focusState describes the review's recorded checks against the judged tree.
func (r *run) focusState(tree string) (string, string, error) {
	e := &evidenceCheck{r: r}
	if tree == "" {
		var err error
		tree, err = e.current()
		if err != nil {
			return "", "", err
		}
	}
	e.tree, e.read = tree, true
	for _, p := range r.sess.ProbeRuns {
		if len(p.Refused) > 0 {
			return "refused", tree, nil
		}
	}
	for _, p := range r.sess.ProbeRuns {
		named, err := e.names(p.Command)
		if err != nil {
			return "", "", err
		}
		if named {
			return "attempted", tree, nil
		}
	}
	return "unavailable", tree, nil
}

// names reports whether command names a file of the current tree, or a directory holding one.
func (e *evidenceCheck) names(command string) (bool, error) {
	tree, err := e.current()
	if err != nil {
		return false, err
	}
	if e.files == nil {
		out, err := e.r.in.Candidate.Repo.OK("ls-tree", "-r", "--name-only", "-z", tree)
		if err != nil {
			return false, err
		}
		e.files = append([]string{}, strings.Split(out, "\x00")...)
	}
	root := e.r.in.Candidate.Root + "/"
	pieces := strings.FieldsFunc(command, func(c rune) bool {
		return unicode.IsSpace(c) || strings.ContainsRune("'\"`$()<>|&;={}", c)
	})
	for _, piece := range pieces {
		piece = strings.TrimPrefix(piece, root)
		for strings.HasPrefix(piece, "./") {
			piece = piece[2:]
		}
		piece = strings.TrimSuffix(piece, "/...")
		piece = strings.TrimSuffix(piece, "/")
		if piece == "" {
			continue
		}
		for _, f := range e.files {
			if f == piece || strings.HasPrefix(f, piece+"/") {
				return true, nil
			}
		}
	}
	return false, nil
}

// probe is the problem of a cited probe that does not establish its requirement, or "".
func (e *evidenceCheck) probe(quoted, ref string, input []any) (string, error) {
	// An exact command wins even if it happens to be spelled like a reference.
	run, known := e.r.latestRun(ref, input)
	byRef := !known
	if byRef {
		at := slices.IndexFunc(e.r.sess.ProbeRuns, func(p ProbeRun) bool { return p.Ref == ref })
		if at < 0 {
			return quoted + " cites a probe that did not run in this review: run its command with shell before citing it", nil
		}
		run = e.r.sess.ProbeRuns[at]
	}
	cites := quoted + " cites probe " + `"` + run.Command + `"`
	which, where := "latest run", "its latest run"
	if byRef {
		cites = quoted + " cites probe " + ref + " (" + strconv.Quote(run.Command) + ")"
		which, where = "recorded run", "that run"
	}
	if len(run.Refused) > 0 {
		name := ""
		if rs := e.r.in.Tools.Restriction; rs != nil {
			name = rs.Name
		}
		return cites + ", which is unrun-by-environment: the reviewer's restricted execution (" + name + ") refused " + strings.Join(run.Refused, "; ") + " in " + where + ", and the outer gates run without this restriction; a check the restriction refused is an environment limitation, neither evidence nor a candidate defect; cite a probe you ran with shell on the current tree that exercises the requirement, or, when nothing can verify it here, submit changes with a blocking finding that quotes the requirement and says its verification could not run", nil
	}
	checkRelevance := func() (string, error) {
		named, err := e.names(run.Command)
		if err != nil {
			return "", err
		}
		if !named {
			return cites + ", which names no file or directory of the current tree: a probe is evidence only when it exercises the candidate; run a focused probe of the requirement with shell on the current tree and cite its exact command", nil
		}
		return "", nil
	}
	// Keep exact-command feedback compatible, including legacy calls with no status.
	if !byRef {
		if problem, err := checkRelevance(); problem != "" || err != nil {
			return problem, err
		}
	}
	if run.Status == nil || *run.Status != 0 {
		observed := "no exit status"
		if run.Status != nil {
			observed = "exit status " + strconv.Itoa(*run.Status)
		}
		return cites + ", whose " + which + " in this review did not succeed (" + observed + "): a probe that did not succeed does not show the requirement met; repair the candidate, or submit changes with a blocking finding that quotes the requirement", nil
	}
	if byRef && run.Tree == "" {
		return cites + " has no recorded tree: run a focused probe on the current tree before citing it", nil
	}
	if run.Tree != "" {
		current, err := e.current()
		if err != nil {
			return "", err
		}
		if run.Tree != current {
			return cites + ", whose " + which + " in this review was on tree " + run.Tree + ", not on the current tree " + current + ": run it again on the current tree before citing it", nil
		}
	}
	if byRef {
		if problem, err := checkRelevance(); problem != "" || err != nil {
			return problem, err
		}
		latest, _ := e.r.latestRun(run.Command, input)
		if latest.Ref != ref {
			return cites + " is not the latest run of that command: cite its latest eligible run instead", nil
		}
	}
	return "", nil
}

// acceptance is the problem of a cited acceptance scenario that the pass under review does not
// show passed on the current tree, or "". An external reviewer cannot run the scenarios, so its
// approval of a tree other than the pass's is not refused for the status a cited scenario had on
// the older tree: evaluate verifies the changed tree first and the next verdict is judged on that
// pass. A ref that identifies no scenario is refused all the same.
func (e *evidenceCheck) acceptance(quoted, ref string) (string, error) {
	pass := e.r.pass
	cites := quoted + " cites acceptance \"" + ref + "\""
	if pass.Acceptance == nil {
		return cites + ", which did not run on the current tree (not_run): naming a scenario is not evidence; " + requirementSuffix, nil
	}
	current, err := e.current()
	if err != nil {
		return "", err
	}
	older := pass.Tree != current
	if older && !e.r.external {
		return cites + ", whose result is of tree " + pass.Tree + ", not of the current tree " + current + ": an earlier result is history and does not establish the requirement on the current tree; " + requirementSuffix, nil
	}
	scenarios := pass.Acceptance.Scenarios
	cited, ambiguous := citedScenarios(ref, scenarios)
	if len(cited) == 0 {
		if len(ambiguous) > 0 {
			names := make([]string, len(ambiguous))
			for i, sc := range ambiguous {
				names[i] = "\"" + sc.Name + "\""
			}
			return cites + ", which is ambiguous: it matches steps of several scenarios and names none of them (" + strings.Join(names, ", ") + "): name the scenario that exercises the requirement, or " + requirementSuffix, nil
		}
		return cites + ", which names no scenario of the acceptance result: name the scenario that exercises the requirement, or " + requirementSuffix, nil
	}
	if older {
		return "", nil
	}
	for _, sc := range cited {
		switch sc.Status {
		case "passed":
		case "failed":
			return quoted + " cites acceptance scenario \"" + sc.Name + "\", which failed on the current tree: the observed result contradicts met; repair the candidate, or submit changes with a blocking finding that quotes the requirement", nil
		default:
			return quoted + " cites acceptance scenario \"" + sc.Name + "\", whose result on the current tree is " + sc.Status + ", not passed: " + requirementSuffix, nil
		}
	}
	return "", nil
}

// check is the problem of a cited configured project check that the pass under review does not
// show passed on the current tree, or "". For an external reviewer on a changed tree, a ref
// naming a configured check of the pass under review is not refused for the older tree so
// evaluate verifies the changed tree first; an unknown check name is refused before verification.
func (e *evidenceCheck) check(quoted, ref string) (string, error) {
	pass := e.r.pass
	name := strings.TrimSpace(ref)
	cites := quoted + " cites check \"" + name + "\""
	if len(pass.Checks) == 0 {
		return cites + ", but the pass under review has no configured check results: " + requirementSuffix, nil
	}
	current, err := e.current()
	if err != nil {
		return "", err
	}
	older := pass.Tree != current
	if older && !e.r.external {
		return cites + ", whose result is of tree " + pass.Tree + ", not of the current tree " + current + ": an earlier result is history and does not establish the requirement on the current tree; " + requirementSuffix, nil
	}
	names := make([]string, 0, len(pass.Checks))
	var found *verify.CommandResult
	for i := range pass.Checks {
		names = append(names, pass.Checks[i].Name)
		if pass.Checks[i].Name == name {
			if found == nil || pass.Checks[i].Status != 0 {
				found = &pass.Checks[i]
			}
		}
	}
	if found == nil {
		return cites + ", which is not a configured check of the pass under review (configured checks: " + strings.Join(names, ", ") + "): cite one of those check names, or " + requirementSuffix, nil
	}
	if older {
		return "", nil
	}
	if found.Status != 0 {
		return cites + ", which failed on the current tree (exit status " + strconv.Itoa(found.Status) + "): the observed result contradicts met; repair the candidate, or submit changes with a blocking finding that quotes the requirement", nil
	}
	if slices.Contains(pass.Failing, found.Name) || slices.Contains(pass.Failing, "check:"+found.Name) {
		return cites + ", which failed on the current tree: the observed result contradicts met; repair the candidate, or submit changes with a blocking finding that quotes the requirement", nil
	}
	return "", nil
}

// citedScenarios are the scenarios ref identifies, in acceptance-result order. Whole scenario
// names and template titles (citing all their scenarios) in ref take precedence over step text; a
// proper substring of another such name does not count. Otherwise a scenario is cited by contained
// step text that occurs in exactly one scenario. When none is cited, ambiguous are the scenarios
// having contained step text shared by several scenarios.
func citedScenarios(ref string, scenarios []verify.ScenarioResult) (cited, ambiguous []verify.ScenarioResult) {
	titles := func(sc verify.ScenarioResult) []string {
		if sc.OutlineName == nil {
			return []string{sc.Name}
		}
		return []string{sc.Name, *sc.OutlineName}
	}
	var contained []string
	for _, sc := range scenarios {
		for _, title := range titles(sc) {
			if title != "" && strings.Contains(ref, title) {
				contained = append(contained, title)
			}
		}
	}
	citedByTitle := func(title string) bool {
		return slices.Contains(contained, title) && !slices.ContainsFunc(contained, func(other string) bool {
			return len(other) > len(title) && strings.Contains(other, title)
		})
	}
	for _, sc := range scenarios {
		if slices.ContainsFunc(titles(sc), citedByTitle) {
			cited = append(cited, sc)
		}
	}
	if len(contained) > 0 {
		return cited, nil
	}
	hasStep := func(sc verify.ScenarioResult, text string) bool {
		for _, step := range sc.Steps {
			if step.Text == text {
				return true
			}
		}
		return false
	}
	for _, sc := range scenarios {
		unique, shared := false, false
		seen := map[string]bool{}
		for _, step := range sc.Steps {
			if step.Text == "" || seen[step.Text] || !strings.Contains(ref, step.Text) {
				continue
			}
			seen[step.Text] = true
			count := 0
			for _, other := range scenarios {
				if hasStep(other, step.Text) {
					count++
				}
			}
			if count == 1 {
				unique = true
			} else {
				shared = true
			}
		}
		if unique {
			cited = append(cited, sc)
		} else if shared {
			ambiguous = append(ambiguous, sc)
		}
	}
	if len(cited) > 0 {
		ambiguous = nil
	}
	return cited, ambiguous
}

// exitStatus is N when a shell result text begins with "exit status: N" and a newline or its
// end, and nil otherwise.
func exitStatus(text string) *int {
	rest, ok := strings.CutPrefix(text, "exit status: ")
	if !ok {
		return nil
	}
	digits, _, _ := strings.Cut(rest, "\n")
	n, err := strconv.Atoi(digits)
	if err != nil || strings.HasPrefix(digits, "+") {
		return nil
	}
	return &n
}

// probeResult puts Kogen's metadata before command output, preserving the status header.
func probeResult(run ProbeRun, text string) string {
	meta := "probe ref: " + run.Ref + "\n\n"
	if run.Status == nil {
		return meta + text
	}
	header, output, _ := strings.Cut(text, "\n")
	return header + "\n" + meta + output
}

// latestRun finds the last recorded run of an exact command. Older sessions may
// have only the conversation's call and output, or the command in Probes.
func (r *run) latestRun(command string, input []any) (ProbeRun, bool) {
	for i := len(r.sess.ProbeRuns) - 1; i >= 0; i-- {
		if r.sess.ProbeRuns[i].Command == command {
			return r.sess.ProbeRuns[i], true
		}
	}
	for i := len(input) - 1; i >= 0; i-- {
		m, _ := input[i].(map[string]any)
		if m["type"] != "function_call" || m["name"] != "shell" {
			continue
		}
		args, _ := m["arguments"].(string)
		if c, _ := tools.DecodeArguments(args)["command"].(string); c != command {
			continue
		}
		run := ProbeRun{Command: command}
		for _, item := range input {
			o, _ := item.(map[string]any)
			if text, _ := o["output"].(string); o["type"] == "function_call_output" && o["call_id"] == m["call_id"] {
				run.Status = exitStatus(text)
			}
		}
		return run, true
	}
	return ProbeRun{Command: command}, slices.Contains(r.sess.Probes, command)
}

// quotes reports whether a blocking finding's message contains text, either as
// prose or as an exact JSON string. A reviewer may quote a requirement containing
// quotation marks using JSON escapes inside its finding's message.
func quotes(findings []map[string]any, text string) bool {
	encoded, _ := json.Marshal(text)
	for _, f := range findings {
		message, _ := f["message"].(string)
		if f["severity"] == "blocking" && (strings.Contains(identity(message), identity(text)) || strings.Contains(identity(message), identity(string(encoded)))) {
			return true
		}
	}
	return false
}

// reviewInteger is v when it is a JSON integer (not a float).
func reviewInteger(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case json.Number:
		text := n.String()
		if strings.ContainsAny(text, ".eE") {
			return 0, false
		}
		value, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			// An integer beyond int64 keeps its sign.
			if strings.HasPrefix(text, "-") {
				return math.MinInt64, true
			}
			return math.MaxInt64, true
		}
		return value, true
	}
	return 0, false
}

// Validate checks a submit_review call of the native reviewer's conversation input as the
// reviewer of in does (REV-4), using its retained session when a checkpoint is supplied.
// It returns the verdict, or the problems to send back.
func Validate(in Input, env Env, args map[string]any, input []any) (*Verdict, []string, error) {
	r := &run{in: in, env: env, pass: in.Evidence.Pass}
	if in.Checkpoint != nil && len(in.Checkpoint.Session) > 0 {
		sess, err := DecodeSession(in.Checkpoint.Session)
		if err != nil {
			return nil, nil, err
		}
		r.sess = sess
	}
	return r.validate(args, input)
}
