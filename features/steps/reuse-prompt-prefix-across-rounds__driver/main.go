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
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type round struct {
	Instructions string           `json:"instructions"`
	Tools        string           `json:"tools"`
	Messages     []string         `json:"messages"`
	Verdict      string           `json:"verdict"`
	Findings     []map[string]any `json:"findings"`
	Error        string           `json:"error"`
}

type driverEnv struct {
	review.Env
	answer   string
	requests []review.Request
}

func (e *driverEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *driverEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests = append(e.requests, r)
	return &provider.Response{Items: []map[string]any{{
		"type": "function_call", "call_id": "call-submit", "name": "submit_review", "arguments": e.answer,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}

func (e *driverEnv) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) {
	return input, nil
}
func (e *driverEnv) Custody() error                     { return nil }
func (e *driverEnv) Unread([]any) ([]string, error)     { return nil, nil }
func (e *driverEnv) Delivered([]any) error              { return nil }
func (e *driverEnv) BaselineIntact() error              { return nil }
func (e *driverEnv) Comparison() []string               { return nil }
func (e *driverEnv) Save(review.Checkpoint) error       { return nil }
func (e *driverEnv) Boundary([]any, *review.Done) error { return nil }
func (e *driverEnv) Reviewed(core.ReviewRecord) error   { return nil }
func (e *driverEnv) Repaired() error                    { return nil }
func (e *driverEnv) Track() error                       { return nil }
func (e *driverEnv) Facts(string) error                 { return nil }
func (e *driverEnv) Progress(string)                    {}
func (e *driverEnv) Event(map[string]any)               {}
func (e *driverEnv) Err() error                         { return nil }
func (e *driverEnv) Write(string, any) error            { return nil }

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func runGit(root string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Acceptance", "GIT_AUTHOR_EMAIL=acceptance@example.invalid",
		"GIT_COMMITTER_NAME=Acceptance", "GIT_COMMITTER_EMAIL=acceptance@example.invalid",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(root, name, text string) {
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

func runRound(root, start string, number int, answer string) round {
	writeFile(root, "app.txt", fmt.Sprintf("ROUND_%d_CHANGE\n", number))
	repo := gitpkg.New(root, nil)
	tree := must(repo.Tree(start, nil))
	env := &driverEnv{answer: answer}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    review.Intent{Slug: "fixture", Text: "# INTENT_SENTINEL\n", Role: project.Role{Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium"}},
		Evidence: review.Evidence{
			Pass:       verify.Pass{N: number, Clean: true, Green: true, Tree: tree},
			Diagnostic: []any{map[string]any{"role": "user", "content": fmt.Sprintf("ROUND_%d_FINDING", number)}},
		},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
		},
		Number: number,
		Run:    review.Run{ID: "fixture-run", Dir: filepath.Join(root, ".kogen/local/runs/fixture-run")},
	}
	res, err := review.Independent{}.Review(context.Background(), in, env)
	out := round{Verdict: res.Record.Verdict, Findings: core.NonNil(res.Record.Findings)}
	if err != nil {
		stop, ok := sys.AsError(err)
		if !ok {
			panic(err)
		}
		out.Error = stop.Class + "/" + stop.Reason
	}
	first := env.requests[0]
	out.Instructions = first.Instructions
	out.Tools = string(must(json.Marshal(first.Tools)))
	for _, item := range first.Input {
		out.Messages = append(out.Messages, string(must(json.Marshal(item))))
	}
	return out
}

func main() {
	root := must(os.MkdirTemp("", "reuse-prompt-prefix-*"))
	defer os.RemoveAll(root)
	runGit(root, "init", "-q", "-b", "main")
	writeFile(root, ".gitignore", ".kogen/local/\n")
	writeFile(root, "app.txt", "start\n")
	writeFile(root, project.FeaturePath("fixture"), "Feature: Fixture\n")
	runGit(root, "add", "-A")
	runGit(root, "commit", "-qm", "start")
	start := runGit(root, "rev-parse", "HEAD")
	writeFile(root, ".kogen/local/knowledge/review.md", "KNOWLEDGE_SENTINEL\n")

	rounds := []round{
		runRound(root, start, 1, `{"verdict":"approve","findings":[]}`),
		runRound(root, start, 2, `{"verdict":"changes","cannot_repair":"the concrete defect","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"the concrete defect"}]}`),
	}
	if err := json.NewEncoder(os.Stdout).Encode(rounds); err != nil {
		panic(err)
	}
}
