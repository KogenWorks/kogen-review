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
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type output struct {
	Verdict     string           `json:"verdict"`
	ErrorClass  string           `json:"error_class"`
	ErrorReason string           `json:"error_reason"`
	ErrorLines  []string         `json:"error_lines"`
	Findings    []map[string]any `json:"findings"`
	Requests    int              `json:"requests"`
	Starts      int              `json:"starts"`
}

type fakeEnv struct {
	dir      string
	requests int
	approve  bool
}

func (e *fakeEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *fakeEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests++
	if !e.approve {
		return nil, r.Input, fmt.Errorf("unexpected model request")
	}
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

type fakeExecutor struct {
	starts int
}

func (x *fakeExecutor) Describe() executor.Descriptor {
	return executor.Descriptor{
		Name:     "fixture-executor",
		Contract: "1",
		Version:  "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{
			executor.RoleReview: {},
		},
	}
}

func (x *fakeExecutor) Start(context.Context, executor.Task, executor.Sink) (executor.Session, error) {
	x.starts++
	return nil, fmt.Errorf("unexpected executor start")
}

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

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: driver <native-own-added|native-own-modified|external-own-added|native-other-added|native-unrelated>")
		os.Exit(2)
	}
	mode := os.Args[1]
	root, err := os.MkdirTemp("", "kogen-review-disallow-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer os.RemoveAll(root)
	runDir, err := os.MkdirTemp("", "kogen-review-disallow-run-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer os.RemoveAll(runDir)

	gitRun(root, "init", "-q", "-b", "main")
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	writeFile(filepath.Join(root, "app.txt"), "start\n")
	writeFile(filepath.Join(root, ".kogen/intents/fixture/acceptance.feature"), "Feature: Fixture\n")
	if mode == "native-own-modified" {
		writeFile(filepath.Join(root, ".kogen/intents/fixture/notes.md"), "start\n")
	}
	gitRun(root, "add", "-A")
	gitRun(root, "commit", "-q", "-m", "start")
	start := gitRun(root, "rev-parse", "HEAD")

	switch mode {
	case "native-own-added", "external-own-added":
		writeFile(filepath.Join(root, ".kogen/intents/fixture/notes.md"), "added\n")
	case "native-own-modified":
		writeFile(filepath.Join(root, ".kogen/intents/fixture/notes.md"), "modified\n")
	case "native-other-added":
		writeFile(filepath.Join(root, ".kogen/intents/other/notes.md"), "added\n")
	case "native-unrelated":
		writeFile(filepath.Join(root, "app.txt"), "updated\n")
	default:
		fmt.Fprintf(os.Stderr, "unknown mode: %s\n", mode)
		os.Exit(2)
	}
	gitRun(root, "add", "-A")
	gitRun(root, "commit", "-q", "-m", "candidate")
	tree := gitRun(root, "rev-parse", "HEAD^{tree}")

	env := &fakeEnv{dir: runDir, approve: mode == "native-unrelated"}
	execFake := &fakeExecutor{}
	in := review.Input{
		Candidate: review.Candidate{
			Root:  root,
			Repo:  gitpkg.New(root, nil),
			Start: start,
			Tree:  tree,
		},
		Intent: review.Intent{
			Slug: "fixture",
			Text: "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n",
			Role: project.Role{Provider: "chatgpt", Model: "fixture-model", Effort: "medium"},
		},
		Evidence: review.Evidence{
			Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree},
		},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools {
				return &tools.Tools{Root: root, Enabled: enabled}
			},
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: runDir,
		},
		Number: 1,
		Run:    review.Run{ID: "disallow-run", Dir: runDir},
	}

	var (
		res  review.Result
		rerr error
	)
	if mode == "external-own-added" {
		r := review.NewExternal(execFake, execFake.Describe(), 2)
		res, rerr = r.Review(context.Background(), in, env)
	} else {
		res, rerr = review.Independent{}.Review(context.Background(), in, env)
	}

	out := output{
		Verdict:  res.Record.Verdict,
		Findings: res.Record.Findings,
		Requests: env.requests,
		Starts:   execFake.starts,
	}
	if out.Findings == nil {
		out.Findings = []map[string]any{}
	}
	if rerr != nil {
		if se, ok := sys.AsError(rerr); ok {
			out.ErrorClass = se.Class
			out.ErrorReason = se.Reason
			out.ErrorLines = se.Lines
		} else {
			out.ErrorReason = rerr.Error()
		}
	}
	if out.ErrorLines == nil {
		out.ErrorLines = []string{}
	}
	enc, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Println(string(enc))
}
