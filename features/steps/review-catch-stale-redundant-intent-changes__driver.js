// The review driver of Intent review-catch-stale-redundant-intent-changes: the Go source of a
// program that the steps (review-catch-stale-redundant-intent-changes__steps.js) build in a copy
// of this checkout. It reads the reviewer's public policy, runs the native reviewer
// (review.Independent) once on the saved candidate of a Git checkout with a scripted model, or runs
// the external reviewer (review.NewExternal) over a fake executor that approves, and writes what it
// observed as one JSON object.
//
// Its environment: STALE_OUT (the observation file) and STALE_MODE=policy (print the public
// instructions and the on-demand prompt, nothing else); otherwise STALE_ROOT (the checkout),
// STALE_START (the commit the candidate was built on), STALE_SLUG (the approved Intent),
// STALE_ANSWERS (a JSON file: one list of tool calls {name, args} per model request, in order),
// STALE_PROTECTED (optional: comma-separated protected paths named in the candidate) and
// STALE_EXTERNAL (optional: whole or parts, to run the external reviewer instead). Env.Verify
// answers a green pass of the checkout's current tree and records that tree. The source has no
// backquote, so it is a raw template here.
module.exports = String.raw`// Command staledriver runs the native reviewer, or the external reviewer over a fake executor, once
// on a saved candidate with a scripted model and writes what the review observed (Intent
// review-catch-stale-redundant-intent-changes).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
		fmt.Fprintln(os.Stderr, "staledriver: "+err.Error())
		os.Exit(1)
	}
}

// env is the review's Env over the checkout: the scripted model and a run folder. Verify answers
// a green pass of the checkout's current tree and records that tree.
type env struct {
	repo         *git.Repo
	start        string
	dir          string
	run          string
	answers      [][]map[string]any
	instructions string
	verified     []string
	requests     int
	last         []any
}

func (e *env) Request(ctx context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests++
	if e.requests == 1 {
		e.instructions = r.Instructions
	}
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

func (e *env) Verify(ctx context.Context) (verify.Pass, error) {
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	e.verified = append(e.verified, tree)
	return verify.Pass{N: 1 + len(e.verified), Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}, nil
}

func (e *env) Feedback(p verify.Pass, completion string) string { return p.Feedback(e.run, completion) }
func (e *env) BaselineIntact() error                            { return nil }
func (e *env) Comparison() []string                             { return nil }
func (e *env) Save(c review.Checkpoint) error                   { return nil }
func (e *env) Boundary([]any, *review.Done) error               { return nil }
func (e *env) Reviewed(core.ReviewRecord) error                 { return nil }
func (e *env) Repaired() error                                  { return nil }
func (e *env) Executor(*core.ExecutorState)                     {}
func (e *env) Track() error                                     { return nil }
func (e *env) Facts(string) error                               { return nil }
func (e *env) Progress(line string)                             { fmt.Fprintln(os.Stderr, line) }
func (e *env) Event(map[string]any)                             {}
func (e *env) Err() error                                       { return nil }

func (e *env) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

var _ review.Env = (*env)(nil)

// fakeExec is an external executor that approves and keeps the tasks it was started with; in
// parts mode it reports a first prompt too large for one session unless it is one review part.
type fakeExec struct {
	tasks []executor.Task
	parts bool
}

func (x *fakeExec) Describe() executor.Descriptor {
	return executor.Descriptor{Name: "fixture-executor", Contract: "1", Version: "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {}}}
}

func (x *fakeExec) Start(ctx context.Context, task executor.Task, emit executor.Sink) (executor.Session, error) {
	x.tasks = append(x.tasks, task)
	return fakeSession{}, nil
}

func (x *fakeExec) FirstPromptBytes(role string, brief executor.Brief) int {
	if x.parts && !strings.HasPrefix(brief.Dynamic, "# Review part ") {
		return 100000000
	}
	return len(brief.Stable) + len(brief.Dynamic)
}

type fakeSession struct{}

func (fakeSession) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: "fixture-executor", Version: "1.0.0", SessionID: "review-session-1"}
}
func (fakeSession) Close() error { return nil }
func (s fakeSession) Round(ctx context.Context, in executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage("{\"verdict\":\"approve\",\"findings\":[]}"), Handle: s.Handle()}, nil
}

func write(out any) error {
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return os.WriteFile(os.Getenv("STALE_OUT"), b, 0o600)
}

func drive() error {
	if os.Getenv("STALE_MODE") == "policy" {
		return write(map[string]any{"instructions": review.ReviewerInstructions(), "on_demand": review.Prompt(true)})
	}
	root, start, slug := os.Getenv("STALE_ROOT"), os.Getenv("STALE_START"), os.Getenv("STALE_SLUG")
	var answers [][]map[string]any
	if raw, err := os.ReadFile(os.Getenv("STALE_ANSWERS")); err == nil {
		if err := json.Unmarshal(raw, &answers); err != nil {
			return fmt.Errorf("the scripted answers are not a JSON list of tool-call lists: %v", err)
		}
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
	dir, err := os.MkdirTemp("", "stale-driver-run-")
	if err != nil {
		return err
	}
	s := sys.New()
	s.Stdout = os.Stderr
	e := &env{repo: repo, start: commit, dir: dir, run: cfg.Acceptance.Run, answers: answers, last: []any{}}
	pass := verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}
	tl := review.Tools{
		Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Session: s, Enabled: enabled} },
		Record: func(tools.Call, tools.Output) map[string]any { return nil },
		Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
			return sess.Round(ctx, in)
		},
		Home: s.Getenv("HOME"),
	}
	var protected []string
	if p := os.Getenv("STALE_PROTECTED"); p != "" {
		protected = strings.Split(p, ",")
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: commit, Tree: pass.Tree, Protected: protected},
		Intent: review.Intent{Slug: slug, Text: string(text), Approval: text,
			Role: project.Role{Provider: "chatgpt", Model: "scripted", Effort: "medium"}},
		Evidence: review.Evidence{Pass: pass, Commands: review.Commands{Fix: cfg.Fix, Checks: cfg.Checks, Acceptance: cfg.Acceptance.Run}},
		Tools:    tl,
		Number:   1,
		Run:      review.Run{ID: "stale-driver", Dir: dir},
	}
	if mode := os.Getenv("STALE_EXTERNAL"); mode != "" {
		x := &fakeExec{parts: mode == "parts"}
		if _, err := review.NewExternal(x, x.Describe(), 4).Review(s.Context(), in, e); err != nil {
			return err
		}
		if len(x.tasks) == 0 {
			return fmt.Errorf("the external review started no task")
		}
		brief := x.tasks[0].Brief
		return write(map[string]any{"task": brief.Stable + brief.Dynamic, "parts": strings.HasPrefix(brief.Dynamic, "# Review part ")})
	}
	res, rerr := review.Independent{}.Review(s.Context(), in, e)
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
	var findings, recordTree any = []any{}, ""
	if b, err := os.ReadFile(filepath.Join(dir, review.File(1))); err == nil {
		var record map[string]any
		if err := json.Unmarshal(b, &record); err != nil {
			return err
		}
		findings, recordTree = record["findings"], record["tree"]
	}
	return write(map[string]any{
		"requests": e.requests, "last_inputs": e.last, "instructions": e.instructions, "verdict": verdict, "stop": stop,
		"problems": problems, "lines": lines, "findings": findings, "record_tree": recordTree,
		"verified": e.verified, "start_tree": tree,
	})
}
`;
