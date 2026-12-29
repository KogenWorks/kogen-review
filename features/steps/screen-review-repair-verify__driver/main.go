//go:build ignore

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

type scriptEnv struct {
	root     string
	start    string
	repo     *gitpkg.Repo
	requests int
	verifies int
	repaired int
	editEach bool
}

func (e *scriptEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests++
	if e.requests > 4 {
		return nil, r.Input, fmt.Errorf("request limit exceeded after %d requests", e.requests)
	}
	if e.editEach {
		content := fmt.Sprintf("repaired %d\n", e.requests)
		if err := os.WriteFile(filepath.Join(e.root, "app.txt"), []byte(content), 0o644); err != nil {
			return nil, nil, err
		}
	}
	args := `{"verdict":"changes","cannot_repair":"needs visual check","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"needs visual check"}]}`
	resp := &provider.Response{
		Items: []map[string]any{{
			"type":      "function_call",
			"call_id":   fmt.Sprintf("call-%d", e.requests),
			"name":      "submit_review",
			"arguments": args,
		}},
		Usage: provider.Usage{Input: 10, Output: 2},
	}
	return resp, r.Input, nil
}

func (e *scriptEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}
func (e *scriptEnv) Unread([]any) ([]string, error) { return nil, nil }
func (e *scriptEnv) Delivered([]any) error          { return nil }
func (e *scriptEnv) Prefill(_ project.Role, _ string, _ []any, input []any) ([]any, error) {
	return input, nil
}
func (e *scriptEnv) Custody() error { return nil }
func (e *scriptEnv) Verify(context.Context) (verify.Pass, error) {
	e.verifies++
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	return verify.Pass{N: e.verifies + 1, Clean: true, Green: true, Tree: tree}, nil
}
func (e *scriptEnv) Feedback(_ verify.Pass, _ string) string { return "failed" }
func (e *scriptEnv) BaselineIntact() error                   { return nil }
func (e *scriptEnv) Comparison() []string                    { return nil }
func (e *scriptEnv) Save(review.Checkpoint) error            { return nil }
func (e *scriptEnv) Boundary([]any, *review.Done) error      { return nil }
func (e *scriptEnv) Reviewed(core.ReviewRecord) error        { return nil }
func (e *scriptEnv) Repaired() error                         { e.repaired++; return nil }
func (e *scriptEnv) Executor(*core.ExecutorState)            {}
func (e *scriptEnv) Track() error                            { return nil }
func (e *scriptEnv) Facts(string) error                      { return nil }
func (e *scriptEnv) Progress(string)                         {}
func (e *scriptEnv) Event(map[string]any)                    {}
func (e *scriptEnv) Write(string, any) error                 { return nil }
func (e *scriptEnv) Err() error                              { return nil }

func gitRun(root string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(path, text string, perm os.FileMode) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(text), perm); err != nil {
		panic(err)
	}
}

func main() {
	mode := "screen-repair"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	root, err := os.MkdirTemp("", "screen-review-repair-verify-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)
	runDir, err := os.MkdirTemp("", "screen-review-repair-run-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(runDir)

	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644)
	writeFile(filepath.Join(root, "app.txt"), "start\n", 0o644)
	writeFile(filepath.Join(root, project.FeaturePath("fixture")), "Feature: Fixture\n", 0o644)
	if mode != "non-screen" {
		writeFile(filepath.Join(root, "scripts", "screen"), "#!/bin/sh\nexit 0\n", 0o755)
	}
	gitRun(root, "init", "-q", "-b", "main")
	gitRun(root, "config", "user.email", "test@example.com")
	gitRun(root, "config", "user.name", "Test")
	gitRun(root, "add", "-A")
	gitRun(root, "commit", "-q", "-m", "start")
	start := gitRun(root, "rev-parse", "HEAD")
	writeFile(filepath.Join(root, "app.txt"), "candidate\n", 0o644)
	repo := gitpkg.New(root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		panic(err)
	}

	intentText := "# Fixture\n\nSlug: fixture\n"
	if mode != "non-screen" {
		intentText += "\n```kogen-design-reference\n" +
			`[{"file":"design/a.png","sha256":"abc","governs":"Main","capture":"a.png"}]` +
			"\n```\n"
	}

	env := &scriptEnv{
		root:     root,
		start:    start,
		repo:     repo,
		editEach: mode != "screen-no-repair",
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    review.Intent{Slug: "fixture", Text: intentText, Role: project.Role{Provider: "chatgpt", Model: "test-model", Effort: "low"}},
		Evidence:  review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
		},
		Number: 1,
		Run:    review.Run{ID: "run-1", Dir: runDir},
	}

	res, rerr := review.Independent{}.Review(context.Background(), in, env)
	errKey := ""
	if rerr != nil {
		if se, ok := sys.AsError(rerr); ok {
			errKey = se.Class + "/" + se.Reason
		} else {
			errKey = rerr.Error()
		}
	}
	_, hasField := reflect.TypeOf(review.Session{}).FieldByName("ReturnedRepair")
	out := map[string]any{
		"mode":                mode,
		"error":               errKey,
		"requests":            env.requests,
		"verifies":            env.verifies,
		"repaired_calls":      env.repaired,
		"repairs":             res.Repairs,
		"verdict":             res.Record.Verdict,
		"has_returned_repair": hasField,
	}
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(out); err != nil {
		panic(err)
	}
}
