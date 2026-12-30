// The review driver of Intent review-refresh-verify-after-repair: the Go source of a program that the steps
// (review-refresh-verify-after-repair__steps.js) build in a copy of this checkout. It runs the native
// reviewer (review.Independent) once on the saved candidate of a Git checkout with a scripted model, a
// fixture Env whose Verify measures the checkout's current tree and counts every call, and optional
// interruption and resume; it writes what the review observed as one JSON object. Environment: RV_ROOT,
// RV_START, RV_SLUG, RV_ANSWERS, RV_OUT, RV_SCENARIO (the one acceptance scenario name), RV_VERIFY
// (green, red or unavailable), RV_INTERRUPT, RV_DRIFT_BEFORE (request|file|text) and RV_DRIFT_VERIFY (file|text).
module.exports = String.raw`// Command refreshdriver runs the native reviewer once on a saved candidate with a scripted model
// and writes what the review observed (Intent review-refresh-verify-after-repair).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

func main() {
	sys.MaybeSupervise(os.Args[1:])
	sys.EnableSupervisor()
	if err := drive(); err != nil {
		fmt.Fprintln(os.Stderr, "refreshdriver: "+err.Error())
		os.Exit(1)
	}
}

// env is the review's Env over the checkout: the scripted model and a run folder; it records what
// the review asked and keeps the last checkpoint it was asked to save.
type env struct {
	repo        *git.Repo
	root        string
	start       string
	dir         string
	run         string
	answers     [][]map[string]any
	interruptAt int
	interrupted bool
	checkpoint  *review.Checkpoint
	verified    []string
	verifies    int
	mode        string
	scenario    string
	driftAt     int
	driftFile   string
	driftText   string
	driftVerify string
	requests    int
	last        []any
}

func (e *env) Request(ctx context.Context, r review.Request) (*provider.Response, []any, error) {
	if e.interruptAt > 0 && !e.interrupted && e.requests+1 == e.interruptAt {
		e.interrupted = true
		return nil, nil, sys.Fail("candidate", "interrupted", "fixture: the request was interrupted before it was sent", 1)
	}
	if e.driftAt > 0 && e.requests+1 == e.driftAt {
		if err := os.WriteFile(filepath.Join(e.root, e.driftFile), []byte(e.driftText), 0o600); err != nil {
			return nil, nil, err
		}
	}
	e.requests++
	last := map[string]any{}
	if n := len(r.Input); n > 0 {
		if m, ok := r.Input[n-1].(map[string]any); ok {
			if m["type"] == "function_call_output" {
				last = map[string]any{"tool_result": m["output"]}
			} else {
				last = map[string]any{"role": m["role"], "content": m["content"]}
			}
		}
	}
	e.last = append(e.last, last)
	if len(e.answers) == 0 {
		return nil, nil, fmt.Errorf("the scripted reviewer has no answer for request %d", e.requests)
	}
	calls := e.answers[0]
	e.answers = e.answers[1:]
	var items []map[string]any
	for i, c := range calls {
		args, err := json.Marshal(c["args"])
		if err != nil {
			return nil, nil, err
		}
		items = append(items, map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call-%d-%d", e.requests, i+1), "name": c["name"], "arguments": string(args)})
	}
	return &provider.Response{Items: items, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}

func (e *env) Prepare(tree string, m review.MaterialSet, role project.Role, instructions string, defs, diagnostic []any) ([]any, error) {
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *env) Unread([]any) ([]string, error) { return nil, nil }
func (e *env) Delivered([]any) error          { return nil }
func (e *env) Custody() error                 { return nil }
func (e *env) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) {
	return input, nil
}

// Verify measures the checkout's current tree: green with the acceptance scenario passed, red
// (mode red) with it failed, or unavailable (mode unavailable). The first call may first change
// a file (driftVerify "file|text"), as a candidate that drifts while it is verified.
func (e *env) Verify(ctx context.Context) (verify.Pass, error) {
	e.verifies++
	if e.driftVerify != "" && e.verifies == 1 {
		name, text, _ := strings.Cut(e.driftVerify, "|")
		if err := os.WriteFile(filepath.Join(e.root, name), []byte(text), 0o600); err != nil {
			return verify.Pass{}, err
		}
	}
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	e.verified = append(e.verified, tree)
	if e.mode == "unavailable" {
		return verify.Pass{}, sys.Fail("candidate", "verification_unavailable", "fixture: the verification could not run", 1)
	}
	return passOf(1+e.verifies, tree, e.scenario, e.mode != "red"), nil
}

// passOf is a pass of tree whose one acceptance scenario passed (green) or failed.
func passOf(n int, tree, scenario string, green bool) verify.Pass {
	status := "passed"
	acc := &verify.Acceptance{Scenarios: []verify.ScenarioResult{{Name: scenario, Status: status}}, Problems: []string{}, BindingProblems: []string{}, Passed: 1}
	p := verify.Pass{N: n, Clean: true, Green: green, Tree: tree, Model: verify.ModelNone, Acceptance: acc}
	if !green {
		acc.Scenarios[0].Status = "failed"
		acc.Passed, acc.Failed, acc.Status = 0, 1, 1
		acc.Problems = []string{"scenario " + scenario + " failed"}
		p.Failing = []string{"acceptance"}
	}
	return p
}

func (e *env) Feedback(p verify.Pass, completion string) string { return p.Feedback(e.run, completion) }

// BaselineIntact refuses a candidate whose protected.txt is not the start commit's.
func (e *env) BaselineIntact() error {
	now, err := os.ReadFile(filepath.Join(e.root, "protected.txt"))
	if err != nil || string(now) != "protected\n" {
		return sys.Fail("candidate", "baseline_changed", "fixture: a protected file changed", 1)
	}
	return nil
}
func (e *env) Comparison() []string { return nil }
func (e *env) Save(c review.Checkpoint) error {
	saved := c
	e.checkpoint = &saved
	return nil
}
func (e *env) Boundary([]any, *review.Done) error { return nil }
func (e *env) Reviewed(core.ReviewRecord) error   { return nil }
func (e *env) Repaired() error                    { return nil }
func (e *env) Executor(*core.ExecutorState)       {}
func (e *env) Track() error                       { return nil }
func (e *env) Facts(string) error                 { return nil }
func (e *env) Progress(line string)               { fmt.Fprintln(os.Stderr, line) }
func (e *env) Event(map[string]any)               {}
func (e *env) Err() error                         { return nil }

func (e *env) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

var _ review.Env = (*env)(nil)

func drive() error {
	root, start, slug := os.Getenv("RV_ROOT"), os.Getenv("RV_START"), os.Getenv("RV_SLUG")
	raw, err := os.ReadFile(os.Getenv("RV_ANSWERS"))
	if err != nil {
		return err
	}
	var answers [][]map[string]any
	if err := json.Unmarshal(raw, &answers); err != nil {
		return fmt.Errorf("the scripted answers are not a JSON list of tool-call lists: %v", err)
	}
	interruptAt := 0
	var driftFile, driftText string
	if v := os.Getenv("RV_INTERRUPT"); v != "" {
		if interruptAt, err = strconv.Atoi(v); err != nil {
			return err
		}
	}
	driftAt := 0
	if v := os.Getenv("RV_DRIFT_BEFORE"); v != "" {
		parts := strings.SplitN(v, "|", 3)
		if len(parts) != 3 {
			return fmt.Errorf("RV_DRIFT_BEFORE is request|file|text")
		}
		if driftAt, err = strconv.Atoi(parts[0]); err != nil {
			return err
		}
		driftFile, driftText = parts[1], parts[2]
	}
	cfg, err := project.LoadConfig(root)
	if err != nil {
		return err
	}
	if cfg.Acceptance == nil {
		return fmt.Errorf("the fixture configures no acceptance command")
	}
	text, err := os.ReadFile(filepath.Join(root, project.IntentDir(slug), "intent.md"))
	if err != nil {
		return err
	}
	repo := git.New(root, nil)
	commit, err := repo.Resolve(start + "^{commit}")
	if err != nil {
		return err
	}
	tree, err := repo.Tree(commit, nil)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "refresh-driver-run-")
	if err != nil {
		return err
	}
	s := sys.New()
	s.Stdout = os.Stderr
	e := &env{repo: repo, root: root, mode: os.Getenv("RV_VERIFY"), scenario: os.Getenv("RV_SCENARIO"), driftVerify: os.Getenv("RV_DRIFT_VERIFY"), start: commit, dir: dir, run: cfg.Acceptance.Run, answers: answers, interruptAt: interruptAt, driftAt: driftAt, driftFile: driftFile, driftText: driftText, last: []any{}}
	pass := passOf(1, tree, os.Getenv("RV_SCENARIO"), true)
	tl := review.Tools{
		Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Session: s, Enabled: enabled} },
		Record: func(tools.Call, tools.Output) map[string]any { return nil },
		Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
			return sess.Round(ctx, in)
		},
		Home: s.Getenv("HOME"),
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: commit, Tree: pass.Tree},
		Intent: review.Intent{Slug: slug, Text: string(text), Approval: text,
			Role: project.Role{Provider: "chatgpt", Model: "scripted", Effort: "medium"}},
		Evidence: review.Evidence{Pass: pass, Commands: review.Commands{Fix: cfg.Fix, Checks: cfg.Checks, Acceptance: cfg.Acceptance.Run}},
		Tools:    tl,
		Number:   1,
		Run:      review.Run{ID: "refresh-driver", Dir: dir},
	}
	res, rerr := review.Independent{}.Review(s.Context(), in, e)
	if se, ok := sys.AsError(rerr); ok && se.Class == "candidate" && se.Reason == "interrupted" {
		if e.checkpoint == nil {
			return fmt.Errorf("the interrupted review saved no checkpoint")
		}
		in.Checkpoint = e.checkpoint
		res, rerr = review.Independent{}.Resume(s.Context(), in, e)
	}
	verdict, stop, problems, lines := res.Record.Verdict, "", []string{}, []string{}
	if rerr != nil {
		se, ok := sys.AsError(rerr)
		if !ok {
			return rerr
		}
		stop = se.Class + "/" + se.Reason
		lines = append(lines, se.Lines...)
		switch {
		case stop == "candidate/review_blocked":
			verdict = "changes"
		case stop == "candidate/review_invalid" && res.Invalid != nil:
			verdict, problems = "invalid", core.NonNil(res.Invalid.Problems)
		default:
			verdict = "error"
		}
	}
	approved := ""
	if rerr == nil && res.Record.Verdict == "approve" {
		approved = res.Pass.Tree
	}
	out, err := json.Marshal(map[string]any{
		"requests": e.requests, "last_inputs": e.last, "verified": core.NonNil(e.verified), "approved_tree": approved, "verdict": verdict, "stop": stop, "problems": problems,
		"lines": lines,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(os.Getenv("RV_OUT"), out, 0o600)
}`;
