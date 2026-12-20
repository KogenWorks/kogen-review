// Command manifest-change-needed-at-runtime__driver runs one scripted external review of a saved
// candidate and writes the native reviewer instructions, SharedTestSupportRule and every session's
// stable brief as one JSON object on stdout.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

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
		fmt.Fprintln(os.Stderr, "manifest-change-needed-at-runtime__driver: "+err.Error())
		os.Exit(1)
	}
}

type env struct {
	repo     *git.Repo
	start    string
	dir      string
	verified int
}

func (e *env) Request(context.Context, review.Request) (*provider.Response, []any, error) {
	return nil, nil, fmt.Errorf("unexpected native model request")
}

func (e *env) Prepare(string, review.MaterialSet, project.Role, string, []any, []any) ([]any, error) {
	return nil, fmt.Errorf("unexpected native prepare")
}

func (e *env) Unread([]any) ([]string, error) { return nil, nil }
func (e *env) Delivered([]any) error          { return nil }
func (e *env) Custody() error                 { return nil }
func (e *env) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) {
	return input, nil
}
func (e *env) Verify(context.Context) (verify.Pass, error) {
	e.verified++
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	return verify.Pass{N: 1 + e.verified, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}, nil
}
func (e *env) Feedback(verify.Pass, string) string { return "" }
func (e *env) BaselineIntact() error               { return nil }
func (e *env) Comparison() []string                { return nil }
func (e *env) Save(review.Checkpoint) error        { return nil }
func (e *env) Boundary([]any, *review.Done) error  { return nil }
func (e *env) Reviewed(core.ReviewRecord) error    { return nil }
func (e *env) Repaired() error                     { return nil }
func (e *env) Executor(*core.ExecutorState)        {}
func (e *env) Track() error                        { return nil }
func (e *env) Facts(string) error                  { return nil }
func (e *env) Progress(line string)                { fmt.Fprintln(os.Stderr, line) }
func (e *env) Event(map[string]any)                {}
func (e *env) Err() error                          { return nil }
func (e *env) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

var _ review.Env = (*env)(nil)

type xexec struct {
	stable []string
}

func (x *xexec) Describe() executor.Descriptor { return descriptor() }

func (x *xexec) Start(_ context.Context, task executor.Task, _ executor.Sink) (executor.Session, error) {
	x.stable = append(x.stable, task.Brief.Stable)
	return &xsession{id: fmt.Sprintf("review-session-%d", len(x.stable))}, nil
}

type xsession struct{ id string }

func (s *xsession) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: "fixture-executor", Version: "1.0.0", SessionID: s.id}
}

func (s *xsession) Close() error { return nil }

func (s *xsession) Round(_ context.Context, _ executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{
		Ending:     executor.EndFinish,
		Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`),
		Handle:     s.Handle(),
		Usage:      executor.Usage{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0), Reasoning: core.Count(0), State: executor.UsageComplete},
	}, nil
}

func descriptor() executor.Descriptor {
	return executor.Descriptor{
		Name:             "fixture-executor",
		Contract:         "1",
		Version:          "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {}},
	}
}

func drive() error {
	root, start := os.Getenv("MCN_ROOT"), os.Getenv("MCN_START")
	text, err := os.ReadFile(filepath.Join(root, project.IntentDir("fixture"), "intent.md"))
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
	dir, err := os.MkdirTemp("", "mcn-driver-run-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	s := sys.New()
	s.Stdout = os.Stderr
	e := &env{repo: repo, start: commit, dir: dir}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: commit, Tree: tree},
		Intent: review.Intent{
			Slug:     "fixture",
			Text:     string(text),
			Approval: text,
			Role:     project.Role{Provider: "openai-compatible", Model: "scripted", Effort: "medium"},
		},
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
		Run:    review.Run{ID: "mcn-driver", Dir: dir},
	}
	x := &xexec{}
	res, rerr := review.NewExternal(x, descriptor(), 4).Review(s.Context(), in, e)
	verdict, stop := res.Record.Verdict, ""
	if rerr != nil {
		verdict, stop = "error", "error/"+rerr.Error()
		if se, ok := sys.AsError(rerr); ok {
			stop = se.Class + "/" + se.Reason
		}
	}
	out := map[string]any{
		"instructions": review.ReviewerInstructions(),
		"rule":         review.SharedTestSupportRule,
		"verdict":      verdict,
		"stop":         stop,
		"sessions":     len(x.stable),
		"stable":       x.stable,
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
