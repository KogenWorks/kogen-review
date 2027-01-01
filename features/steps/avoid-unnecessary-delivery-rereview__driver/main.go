package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type driverEnv struct {
	review.Env
	answers    []*provider.Response
	requests   []review.Request
	verifies   []verify.Pass
	progress   []string
	saves      []review.Checkpoint
	boundaryFn func([]any, *review.Done) error
}

func (h *driverEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	h.requests = append(h.requests, r)
	a := h.answers[0]
	h.answers = h.answers[1:]
	return a, r.Input, nil
}
func (h *driverEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}
func (h *driverEnv) Unread([]any) ([]string, error) { return nil, nil }
func (h *driverEnv) Delivered([]any) error          { return nil }
func (h *driverEnv) Custody() error                 { return nil }
func (h *driverEnv) Verify(context.Context) (verify.Pass, error) {
	p := h.verifies[0]
	h.verifies = h.verifies[1:]
	return p, nil
}
func (h *driverEnv) BaselineIntact() error            { return nil }
func (h *driverEnv) Comparison() []string             { return nil }
func (h *driverEnv) Save(c review.Checkpoint) error   { h.saves = append(h.saves, c); return nil }
func (h *driverEnv) Reviewed(core.ReviewRecord) error { return nil }
func (h *driverEnv) Repaired() error                  { return nil }
func (h *driverEnv) Track() error                     { return nil }
func (h *driverEnv) Facts(string) error               { return nil }
func (h *driverEnv) Progress(line string)             { h.progress = append(h.progress, line) }
func (h *driverEnv) Event(map[string]any)             {}
func (h *driverEnv) Err() error                       { return nil }
func (h *driverEnv) Write(string, any) error          { return nil }
func (h *driverEnv) Boundary(input []any, done *review.Done) error {
	if h.boundaryFn != nil {
		return h.boundaryFn(input, done)
	}
	return nil
}

func runGit(root string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(path, text string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

func approveResponse() *provider.Response {
	return &provider.Response{Items: []map[string]any{{
		"type": "function_call", "call_id": "call-submit", "name": "submit_review", "arguments": `{"verdict":"approve","findings":[]}`,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}
}

func makeFixture() (review.Input, *gitpkg.Repo, string, string, func()) {
	root, err := os.MkdirTemp("", "delivery-rereview-*")
	if err != nil {
		panic(err)
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	runGit(root, "init", "-q", "-b", "main")
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	writeFile(filepath.Join(root, "build/protected_edits_test.go"), "package build\n")
	writeFile(filepath.Join(root, project.FeaturePath("fixture")), "Feature: Fixture\n")
	runGit(root, "add", "-A")
	runGit(root, "commit", "-q", "-m", "start")
	start := runGit(root, "rev-parse", "HEAD")
	repo := gitpkg.New(root, nil)
	seen, err := repo.Tree(start, nil)
	if err != nil {
		panic(err)
	}
	dir := filepath.Join(root, ".kogen/local/runs/fixture-run")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		panic(err)
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: seen},
		Intent:    review.Intent{Slug: "fixture", Text: "# Fixture intent\n", Role: project.Role{Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium"}},
		Evidence:  review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: seen}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: os.Getenv("HOME"),
		},
		Number: 1,
		Run:    review.Run{ID: "fixture-run", Dir: dir},
	}
	return in, repo, start, seen, cleanup
}

func emit(v any) {
	enc := json.NewEncoder(os.Stdout)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
}

func hasDeliveryRejection(lines []string) bool {
	return slices.ContainsFunc(lines, func(l string) bool {
		return strings.Contains(l, "changed after its contents were delivered")
	})
}

func main() {
	if len(os.Args) < 2 {
		panic("missing mode")
	}
	mode := os.Args[1]
	in, repo, start, _, cleanup := makeFixture()
	defer cleanup()

	switch mode {
	case "checkpoint-after-write", "resume-after-write":
		stopErr := errors.New("interrupted")
		writeResp := &provider.Response{Items: []map[string]any{{
			"type": "function_call", "call_id": "call-write", "name": "write_file",
			"arguments": `{"path":"build/protected_edits_test.go","content":"package build\n\nfunc TestUpdated() {}\n"}`,
		}}, Usage: provider.Usage{Input: 10, Output: 2}}
		env := &driverEnv{
			answers: []*provider.Response{writeResp},
			boundaryFn: func(_ []any, done *review.Done) error {
				if done != nil {
					return stopErr
				}
				return nil
			},
		}
		_, err := (review.Independent{}).Review(context.Background(), in, env)
		if !errors.Is(err, stopErr) {
			panic(fmt.Sprintf("unexpected err: %v", err))
		}
		edited, err := repo.Tree(start, nil)
		if err != nil {
			panic(err)
		}
		last := env.saves[len(env.saves)-1]
		sess, err := review.DecodeSession(last.Session)
		if err != nil {
			panic(err)
		}
		if mode == "checkpoint-after-write" {
			emit(map[string]any{
				"edited_tree": edited,
				"saved_seen":  sess.Seen,
				"matched":     sess.Seen == edited,
			})
			return
		}
		resumeIn := in
		resumeIn.Checkpoint = &last
		resumeEnv := &driverEnv{
			answers:  []*provider.Response{approveResponse()},
			verifies: []verify.Pass{{N: 2, Clean: true, Green: true, Tree: edited}},
		}
		res, err := (review.Independent{}).Resume(context.Background(), resumeIn, resumeEnv)
		if err != nil {
			panic(err)
		}
		emit(map[string]any{
			"verdict":            res.Record.Verdict,
			"repairs":            res.Repairs,
			"delivery_rejection": hasDeliveryRejection(resumeEnv.progress),
		})
	case "external-edit":
		writeFile(filepath.Join(in.Candidate.Root, "build/protected_edits_test.go"), "package build\n\nfunc TestExternal() {}\n")
		edited, err := repo.Tree(start, nil)
		if err != nil {
			panic(err)
		}
		env := &driverEnv{
			answers:  []*provider.Response{approveResponse(), approveResponse()},
			verifies: []verify.Pass{{N: 2, Clean: true, Green: true, Tree: edited}},
		}
		res, err := (review.Independent{}).Review(context.Background(), in, env)
		if err != nil {
			panic(err)
		}
		lastMsg, _ := env.requests[1].Input[len(env.requests[1].Input)-1].(map[string]any)
		content, _ := lastMsg["content"].(string)
		emit(map[string]any{
			"verdict":            res.Record.Verdict,
			"repairs":            res.Repairs,
			"delivery_rejection": hasDeliveryRejection(env.progress),
			"has_diff":           strings.Contains(content, "diff --git a/build/protected_edits_test.go b/build/protected_edits_test.go"),
		})
	default:
		panic("unknown mode: " + mode)
	}
}
