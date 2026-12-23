// Command review-judges-permitted-silencing__driver runs one scripted review of a saved candidate
// and writes, as one JSON object on stdout, how it ended and every text that told a reviewer what
// to do. SILENCING_MODE selects the review: native (the instructions of each model request),
// external (the review task of each executor session) or on_demand (the native reviewer's
// instructions in that reading mode, which a caller asks of the package; no review runs).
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

const approval = `{"verdict":"approve","findings":[]}`

func main() {
	sys.MaybeSupervise(os.Args[1:])
	sys.EnableSupervisor()
	if err := drive(); err != nil {
		fmt.Fprintln(os.Stderr, "review-judges-permitted-silencing__driver: "+err.Error())
		os.Exit(1)
	}
}

// env is the review's Env over the checkout. Its model approves in every request; texts collects
// what the reviewers were told.
type env struct {
	repo     *git.Repo
	start    string
	dir      string
	verified int
	texts    []string
}

func (e *env) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.texts = append(e.texts, r.Instructions)
	call := map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call-%d", len(e.texts)), "name": review.SubmitReviewTool, "arguments": approval}
	return &provider.Response{Items: []map[string]any{call}, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}

func (e *env) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	input := append([]any{map[string]any{"role": "user", "content": m.Authority}}, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *env) Verify(context.Context) (verify.Pass, error) {
	e.verified++
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	return verify.Pass{N: 1 + e.verified, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}, nil
}

func (e *env) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

func (e *env) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) { return input, nil }
func (e *env) Unread([]any) ([]string, error)                                  { return nil, nil }
func (e *env) Delivered([]any) error                                           { return nil }
func (e *env) Custody() error                                                  { return nil }
func (e *env) Feedback(verify.Pass, string) string                             { return "" }
func (e *env) BaselineIntact() error                                           { return nil }
func (e *env) Comparison() []string                                            { return nil }
func (e *env) Save(review.Checkpoint) error                                    { return nil }
func (e *env) Boundary([]any, *review.Done) error                              { return nil }
func (e *env) Reviewed(core.ReviewRecord) error                                { return nil }
func (e *env) Repaired() error                                                 { return nil }
func (e *env) Executor(*core.ExecutorState)                                    {}
func (e *env) Track() error                                                    { return nil }
func (e *env) Facts(string) error                                              { return nil }
func (e *env) Progress(line string)                                            { fmt.Fprintln(os.Stderr, line) }
func (e *env) Event(map[string]any)                                            {}
func (e *env) Err() error                                                      { return nil }

// exec is an external executor whose sessions approve; it keeps the review task each was given.
type exec struct{ e *env }

func (x exec) Describe() executor.Descriptor {
	return executor.Descriptor{Name: "fixture-executor", Contract: "1", Version: "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {}}}
}

func (x exec) Start(_ context.Context, task executor.Task, _ executor.Sink) (executor.Session, error) {
	const heading = "# Review task\n\n"
	at := strings.LastIndex(task.Brief.Stable, heading)
	if at < 0 {
		return nil, fmt.Errorf("the brief has no %q heading", heading)
	}
	x.e.texts = append(x.e.texts, task.Brief.Stable[at:])
	return session{id: fmt.Sprintf("review-session-%d", len(x.e.texts))}, nil
}

type session struct{ id string }

func (s session) Close() error { return nil }
func (s session) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: "fixture-executor", Version: "1.0.0", SessionID: s.id}
}

func (s session) Round(context.Context, executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage(approval), Handle: s.Handle(),
		Usage: executor.Usage{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0), Reasoning: core.Count(0), State: executor.UsageComplete}}, nil
}

func write(ending string, texts []string) error {
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"ending": ending, "texts": texts})
}

func drive() error {
	mode := os.Getenv("SILENCING_MODE")
	if mode == "on_demand" {
		return write("approve", []string{review.Prompt(true)})
	}
	root := os.Getenv("SILENCING_ROOT")
	text, err := os.ReadFile(filepath.Join(root, project.IntentDir("fixture"), "intent.md"))
	if err != nil {
		return err
	}
	repo := git.New(root, nil)
	start, err := repo.Resolve(os.Getenv("SILENCING_START") + "^{commit}")
	if err != nil {
		return err
	}
	tree, err := repo.Tree(start, nil)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "silencing-run-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s := sys.New()
	s.Stdout = os.Stderr
	e := &env{repo: repo, start: start, dir: dir}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent: review.Intent{Slug: "fixture", Text: string(text), Approval: text,
			Role: project.Role{Provider: "openai-compatible", Model: "scripted", Effort: "medium"}},
		Evidence: review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Session: s, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: s.Getenv("HOME"),
		},
		Number: 1,
		Run:    review.Run{ID: "silencing", Dir: dir},
	}
	var reviewer review.Reviewer
	switch mode {
	case "native":
		reviewer = review.Independent{}
	case "external":
		reviewer = review.NewExternal(exec{e}, exec{e}.Describe(), 4)
	default:
		return fmt.Errorf("unknown SILENCING_MODE %q", mode)
	}
	res, err := reviewer.Review(s.Context(), in, e)
	if err != nil {
		return write("stopped: "+err.Error(), e.texts)
	}
	return write(res.Record.Verdict, e.texts)
}
