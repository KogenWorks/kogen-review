package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type fakeEnv struct {
	dir      string
	requests int
	material review.MaterialSet
}

func (e *fakeEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	e.material = m
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *fakeEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests++
	return &provider.Response{
		ID: "resp-1",
		Items: []map[string]any{
			{
				"type":      "function_call",
				"call_id":   "call-1",
				"name":      review.SubmitReviewTool,
				"arguments": `{"verdict":"approve","findings":[]}`,
			},
		},
	}, r.Input, nil
}

func (e *fakeEnv) Unread([]any) ([]string, error)                               { return nil, nil }
func (e *fakeEnv) Delivered([]any) error                                        { return nil }
func (e *fakeEnv) Prefill(_ project.Role, _ string, _, in []any) ([]any, error) { return in, nil }
func (e *fakeEnv) Custody() error                                               { return nil }
func (e *fakeEnv) Verify(context.Context) (verify.Pass, error) {
	return verify.Pass{}, fmt.Errorf("unexpected verify")
}
func (e *fakeEnv) Feedback(verify.Pass, string) string { return "" }
func (e *fakeEnv) BaselineIntact() error               { return nil }
func (e *fakeEnv) Comparison() []string                { return nil }
func (e *fakeEnv) Save(review.Checkpoint) error        { return nil }
func (e *fakeEnv) Boundary([]any, *review.Done) error  { return nil }
func (e *fakeEnv) Reviewed(core.ReviewRecord) error    { return nil }
func (e *fakeEnv) Repaired() error                     { return nil }
func (e *fakeEnv) Executor(*core.ExecutorState)        {}
func (e *fakeEnv) Track() error                        { return nil }
func (e *fakeEnv) Facts(string) error                  { return nil }
func (e *fakeEnv) Progress(string)                     {}
func (e *fakeEnv) Event(map[string]any)                {}
func (e *fakeEnv) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}
func (e *fakeEnv) Err() error { return nil }

func gitRun(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %s: %v", args, out, err))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(path, content string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		panic(err)
	}
}

type output struct {
	Verdict   string           `json:"verdict"`
	Error     string           `json:"error"`
	Findings  []map[string]any `json:"findings"`
	Requests  int              `json:"requests"`
	Authority string           `json:"authority"`
	Source    string           `json:"source"`
}

type change struct {
	Path    string  `json:"path"`
	Content *string `json:"content"`
}

type scenario struct {
	Start   []change `json:"start"`
	Changes []change `json:"changes"`
}

func apply(root string, changes []change) {
	for _, c := range changes {
		path := filepath.Join(root, c.Path)
		if c.Content != nil {
			writeFile(path, *c.Content)
		} else if err := os.Remove(path); err != nil {
			panic(err)
		}
	}
}

func main() {
	var s scenario
	if err := json.NewDecoder(os.Stdin).Decode(&s); err != nil {
		panic(err)
	}
	root, err := os.MkdirTemp("", "kogen-review-removed-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)
	runDir, err := os.MkdirTemp("", "kogen-review-removed-run-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(runDir)

	gitRun(root, "init", "-q", "-b", "main")
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	writeFile(filepath.Join(root, ".kogen/intents/fixture/acceptance.feature"), "Feature: Fixture\n")
	apply(root, s.Start)
	gitRun(root, "add", "-A")
	gitRun(root, "commit", "-q", "-m", "start")
	start := gitRun(root, "rev-parse", "HEAD")
	apply(root, s.Changes)
	gitRun(root, "add", "-A")
	gitRun(root, "commit", "-q", "-m", "candidate")
	tree := gitRun(root, "rev-parse", "HEAD^{tree}")

	env := &fakeEnv{dir: runDir}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: gitpkg.New(root, nil), Start: start, Tree: tree},
		Intent: review.Intent{
			Slug: "fixture",
			Text: "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n",
			Role: project.Role{Provider: "chatgpt", Model: "fixture-model", Effort: "medium"},
		},
		Evidence: review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Home:   runDir,
		},
		Number: 1,
		Run:    review.Run{ID: "removed-run", Dir: runDir},
	}
	res, rerr := review.Independent{}.Review(context.Background(), in, env)
	if env.material.Source == "" {
		env.material, err = review.MaterialOf(in)
		if err != nil {
			panic(err)
		}
	}
	out := output{
		Verdict:   res.Record.Verdict,
		Findings:  res.Record.Findings,
		Requests:  env.requests,
		Authority: env.material.Authority,
		Source:    env.material.Source,
	}
	if rerr != nil {
		out.Error = rerr.Error()
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
