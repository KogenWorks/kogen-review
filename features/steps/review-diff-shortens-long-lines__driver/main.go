// The acceptance driver reads one candidate from stdin, makes it in a temporary Git repository and
// prints as JSON what the review of it reads: the source review.MaterialOf returns and, when asked,
// the parts an external review sends and the message the native reviewer gets about later changes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// files are paths to texts; a null text deletes the path.
type files map[string]*string

// change is the start commit's files, what the candidate writes, the prompt limit of an external
// review in parts (0: none) and what is written after the candidate was delivered (none: null).
type change struct {
	Start     files `json:"start"`
	Candidate files `json:"candidate"`
	Limit     int   `json:"limit"`
	Later     files `json:"later"`
}

type output struct {
	Source      string            `json:"source"`
	PartsSource string            `json:"parts_source"`
	LineDiffs   map[string]string `json:"line_diffs"`
	Parts       []string          `json:"parts"`
	Delivery    string            `json:"delivery"`
}

const approve = `{"verdict":"approve","findings":[]}`

// env is the caller of the review: the native reviewer approves at every request and every
// verification of the checkout is green.
type env struct {
	review.Env
	repo     *git.Repo
	start    string
	requests []review.Request
}

func (e *env) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests = append(e.requests, r)
	return &provider.Response{Items: []map[string]any{{
		"type": "function_call", "call_id": "call-submit", "name": "submit_review", "arguments": approve,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}
func (e *env) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}
func (e *env) Verify(context.Context) (verify.Pass, error) {
	tree, err := e.repo.Tree(e.start, nil)
	return verify.Pass{N: 2, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}, err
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
func (e *env) Progress(string)                                                 {}
func (e *env) Event(map[string]any)                                            {}
func (e *env) Err() error                                                      { return nil }
func (e *env) Write(string, any) error                                         { return nil }

// external is an executor whose sessions keep their brief and approve. Only the dynamic text
// counts against its prompt limit.
type external struct {
	limit  int
	briefs []executor.Brief
}

type session struct{ id string }

func (x *external) Describe() executor.Descriptor {
	return executor.Descriptor{Name: "fixture-executor", Contract: "1", Version: "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {}}}
}
func (x *external) FirstPromptBytes(_ string, b executor.Brief) int { return len(b.Dynamic) }
func (x *external) FirstPromptLimit(string) int                     { return x.limit }
func (x *external) Start(_ context.Context, task executor.Task, _ executor.Sink) (executor.Session, error) {
	x.briefs = append(x.briefs, task.Brief)
	return session{fmt.Sprintf("session-%d", len(x.briefs))}, nil
}
func (s session) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: "fixture-executor", Version: "1.0.0", SessionID: s.id}
}
func (s session) Close() error { return nil }
func (s session) Round(context.Context, executor.Input) (executor.RoundResult, error) {
	none := core.Count(0)
	return executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage(approve), Handle: s.Handle(),
		Usage: executor.Usage{Input: none, Cached: none, Output: none, Reasoning: none, State: executor.UsageComplete}}, nil
}

func write(root string, fs files) error {
	for path, text := range fs {
		name := filepath.Join(root, path)
		if text == nil {
			if err := os.Remove(name); err != nil {
				return err
			}
			continue
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(*text), 0o644)); err != nil {
			return err
		}
	}
	return nil
}

func observe(c change, root, runDir string) (output, error) {
	out := output{LineDiffs: map[string]string{}}
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test")
		b, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %v: %w", args, err)
		}
		return string(b), nil
	}
	if _, err := run("init", "-q"); err != nil {
		return out, err
	}
	feature := "Feature: Fixture\n"
	if err := errors.Join(write(root, files{project.FeaturePath("fixture"): &feature}), write(root, c.Start)); err != nil {
		return out, err
	}
	if _, err := run("add", "-A"); err != nil {
		return out, err
	}
	if _, err := run("-c", "commit.gpgsign=false", "commit", "-qm", "start"); err != nil {
		return out, err
	}
	start, err := run("rev-parse", "HEAD")
	if err != nil {
		return out, err
	}
	start = strings.TrimSpace(start)
	if err := write(root, c.Candidate); err != nil {
		return out, err
	}
	repo := git.New(root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		return out, err
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    review.Intent{Slug: "fixture", Text: "# Fixture\n", Role: project.Role{Provider: "chatgpt", Model: "fixture-model", Effort: "medium"}},
		Evidence:  review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, s executor.Session, in executor.Input) (executor.RoundResult, error) {
				return s.Round(ctx, in)
			},
			Home: os.Getenv("HOME"),
		},
		Number: 1,
		Run:    review.Run{ID: "run", Dir: runDir},
	}
	m, err := review.MaterialOf(in)
	if err != nil {
		return out, err
	}
	out.Source, out.PartsSource = m.Source, m.PartsSource
	for path := range c.Candidate {
		diff, err := run("diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", start, tree, "--", path)
		if err != nil {
			return out, err
		}
		out.LineDiffs[path] = diff
	}
	e := &env{repo: repo, start: start}
	if c.Limit > 0 {
		x := &external{limit: c.Limit}
		if _, err := review.NewExternal(x, x.Describe(), 4).Review(context.Background(), in, e); err != nil {
			return out, err
		}
		for _, b := range x.briefs {
			out.Parts = append(out.Parts, b.Dynamic)
		}
	}
	if c.Later != nil {
		if err := write(root, c.Later); err != nil {
			return out, err
		}
		if _, err := (review.Independent{}).Review(context.Background(), in, e); err != nil {
			return out, err
		}
		if len(e.requests) != 2 {
			return out, fmt.Errorf("requests of the native review: got %d, want 2", len(e.requests))
		}
		sent := e.requests[1].Input
		last, _ := sent[len(sent)-1].(map[string]any)
		out.Delivery, _ = last["content"].(string)
	}
	return out, nil
}

func main() {
	log.SetFlags(0)
	var c change
	if err := json.NewDecoder(os.Stdin).Decode(&c); err != nil {
		log.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "long-lines-")
	if err != nil {
		log.Fatal(err)
	}
	root, runDir := filepath.Join(dir, "checkout"), filepath.Join(dir, "run")
	out, err := output{}, errors.Join(os.Mkdir(root, 0o755), os.Mkdir(runDir, 0o755))
	if err == nil {
		out, err = observe(c, root, runDir)
	}
	if err := errors.Join(err, os.RemoveAll(dir)); err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		log.Fatal(err)
	}
}
