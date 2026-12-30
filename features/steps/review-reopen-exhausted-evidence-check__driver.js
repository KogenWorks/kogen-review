// The review driver of Intent review-reopen-exhausted-evidence-check: the Go source of a program
// that the steps (review-reopen-exhausted-evidence-check__steps.js) build in a copy of this
// checkout. It runs the native reviewer (review.Independent) on the saved candidate of a Git
// checkout with a scripted model, then resumes it from its last saved checkpoint once per list of
// resume answers, and writes what every phase observed as one JSON object.
//
// Its environment: REOPEN_ROOT (the checkout), REOPEN_START (the commit the candidate was built
// on), REOPEN_SLUG (the approved Intent), REOPEN_ANSWERS (a JSON file: {"saved": [...], "resumes":
// [[...], ...]} where each list holds one list of tool calls {name, args} per model request),
// REOPEN_OUT (the observation file), REOPEN_TOUCH (optional: a file name that is written into the
// checkout before the first resume) and REOPEN_VERIFY (optional: "refuse" makes every
// Env.Verify fail). The review is given a green pass of the candidate that records acceptance not
// run; Env.Verify answers a green pass of the checkout's current tree. The source has no
// backquote, so it is a raw template here.
module.exports = String.raw`// Command reopendriver runs the native reviewer on a saved candidate with a scripted model, resumes
// it from its checkpoints and writes what each phase observed (Intent
// review-reopen-exhausted-evidence-check).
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
		fmt.Fprintln(os.Stderr, "reopendriver: "+err.Error())
		os.Exit(1)
	}
}

const budgetNotice = "Your review working budget is spent. "

// env is the review's Env over the checkout: the scripted model and a run folder; it records what
// the review asked in the current phase and keeps the last checkpoint it was asked to save.
type env struct {
	repo       *git.Repo
	start      string
	dir        string
	run        string
	answers    [][]map[string]any
	refuse     bool
	checkpoint *review.Checkpoint
	verified   int
	requests   []map[string]any
}

// Request answers with the next scripted list of tool calls and records whether the request was
// restricted: it requires a tool, or its last input is the spent-working-budget notice.
func (e *env) Request(ctx context.Context, r review.Request) (*provider.Response, []any, error) {
	n := len(e.requests) + 1
	restricted := r.ForceTool != ""
	last := map[string]any{}
	if k := len(r.Input); k > 0 {
		if m, ok := r.Input[k-1].(map[string]any); ok {
			if m["type"] == "function_call_output" {
				last = map[string]any{"tool_result": m["output"]}
			} else {
				last = map[string]any{"role": m["role"]}
				if text, _ := m["content"].(string); m["role"] == "user" && strings.HasPrefix(text, budgetNotice) {
					restricted = true
				}
			}
		}
	}
	e.requests = append(e.requests, map[string]any{"restricted": restricted, "last": last})
	if len(e.answers) == 0 {
		return nil, nil, fmt.Errorf("the scripted reviewer has no answer for request %d of this phase", n)
	}
	calls := e.answers[0]
	e.answers = e.answers[1:]
	var items []map[string]any
	for i, c := range calls {
		args, err := json.Marshal(c["args"])
		if err != nil {
			return nil, nil, err
		}
		items = append(items, map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call-%d-%d", n, i+1), "name": c["name"], "arguments": string(args)})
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

// Verify answers a green pass of the checkout's current tree, or refuses.
func (e *env) Verify(ctx context.Context) (verify.Pass, error) {
	if e.refuse {
		return verify.Pass{}, sys.Fail("verification", "refused", "fixture: verification was refused", 1)
	}
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	e.verified++
	return verify.Pass{N: 1 + e.verified, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}, nil
}

func (e *env) Feedback(p verify.Pass, completion string) string { return p.Feedback(e.run, completion) }
func (e *env) BaselineIntact() error                            { return nil }
func (e *env) Comparison() []string                             { return nil }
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

func count(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func drive() error {
	root, start, slug := os.Getenv("REOPEN_ROOT"), os.Getenv("REOPEN_START"), os.Getenv("REOPEN_SLUG")
	raw, err := os.ReadFile(os.Getenv("REOPEN_ANSWERS"))
	if err != nil {
		return err
	}
	var parts map[string]json.RawMessage
	var saved [][]map[string]any
	var resumes [][][]map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		return fmt.Errorf("the scripted answers are not {saved, resumes}: %v", err)
	}
	if err := json.Unmarshal(parts["saved"], &saved); err != nil {
		return fmt.Errorf("the saved answers are not a list of tool-call lists: %v", err)
	}
	if err := json.Unmarshal(parts["resumes"], &resumes); err != nil {
		return fmt.Errorf("the resume answers are not lists of tool-call lists: %v", err)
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
	dir, err := os.MkdirTemp("", "reopen-driver-run-")
	if err != nil {
		return err
	}
	s := sys.New()
	s.Stdout = os.Stderr
	e := &env{repo: repo, start: commit, dir: dir, run: cfg.Acceptance.Run}
	pass := verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}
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
		Run:      review.Run{ID: "reopen-driver", Dir: dir},
	}

	phases := []any{}
	phase := func(name string, res review.Result, rerr error) error {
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
		var requirements, unverified any = nil, []any{}
		if b, err := os.ReadFile(filepath.Join(dir, review.File(1))); err == nil {
			var record map[string]any
			if err := json.Unmarshal(b, &record); err != nil {
				return err
			}
			requirements = record["requirements"]
			if u, ok := record["unverified"]; ok {
				unverified = u
			}
		}
		state := map[string]any{}
		if e.checkpoint != nil {
			sess, err := review.DecodeSession(e.checkpoint.Session)
			if err != nil {
				return err
			}
			state = map[string]any{
				"requests": sess.Requests, "rejected": sess.Rejected, "no_tool": sess.NoTool, "probes": len(sess.Probes),
				"usage_input": count(sess.Usage.Input), "usage_output": count(sess.Usage.Output),
			}
		}
		phases = append(phases, map[string]any{
			"name": name, "requests": e.requests, "verdict": verdict, "stop": stop, "problems": problems,
			"lines": lines, "requirements": requirements, "unverified": unverified, "session": state,
		})
		e.requests = []map[string]any{}
		_ = os.Remove(filepath.Join(dir, review.File(1)))
		return nil
	}

	e.requests = []map[string]any{}
	e.answers = saved
	res, rerr := review.Independent{}.Review(s.Context(), in, e)
	if err := phase("saved", res, rerr); err != nil {
		return err
	}
	for i, answers := range resumes {
		if e.checkpoint == nil {
			return fmt.Errorf("the review saved no checkpoint to resume from")
		}
		if i == 0 {
			if name := os.Getenv("REOPEN_TOUCH"); name != "" {
				if err := os.WriteFile(filepath.Join(root, name), []byte("changed after the review stopped\n"), 0o644); err != nil {
					return err
				}
			}
			e.refuse = os.Getenv("REOPEN_VERIFY") == "refuse"
		}
		e.answers = answers
		in.Checkpoint = e.checkpoint
		res, rerr = review.Independent{}.Resume(s.Context(), in, e)
		if err := phase(fmt.Sprintf("resume %d", i+1), res, rerr); err != nil {
			return err
		}
	}
	out, err := json.Marshal(map[string]any{"phases": phases})
	if err != nil {
		return err
	}
	return os.WriteFile(os.Getenv("REOPEN_OUT"), out, 0o600)
}
`;
