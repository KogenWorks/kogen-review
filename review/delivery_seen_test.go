package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

type seenTrackingEnv struct {
	deliveryEnv
	saves      []Checkpoint
	boundaryFn func([]any, *Done) error
}

func (h *seenTrackingEnv) Save(c Checkpoint) error {
	h.saves = append(h.saves, c)
	return nil
}

func (h *seenTrackingEnv) Boundary(input []any, done *Done) error {
	if h.boundaryFn != nil {
		return h.boundaryFn(input, done)
	}
	return nil
}

func newSeenFixture(t *testing.T) (Input, *gitpkg.Repo, string, string) {
	t.Helper()
	root := t.TempDir()
	deliveryGit(t, root, "init", "-q", "-b", "main")
	deliveryWrite(t, filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	deliveryWrite(t, filepath.Join(root, "build/protected_edits_test.go"), "package build\n")
	deliveryWrite(t, filepath.Join(root, project.FeaturePath("fixture")), "Feature: Fixture\n")
	deliveryGit(t, root, "add", "-A")
	deliveryGit(t, root, "commit", "-q", "-m", "start")
	start := deliveryGit(t, root, "rev-parse", "HEAD")
	repo := gitpkg.New(root, nil)
	seen, err := repo.Tree(start, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".kogen/local/runs/fixture-run")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	in := Input{
		Candidate: Candidate{Root: root, Repo: repo, Start: start, Tree: seen},
		Intent:    Intent{Slug: "fixture", Text: "# Fixture intent\n", Role: project.Role{Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium"}},
		Evidence:  Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: seen}},
		Tools: Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: os.Getenv("HOME"),
		},
		Number: 1,
		Run:    Run{ID: "fixture-run", Dir: dir},
	}
	return in, repo, start, seen
}

func TestReviewerOwnedWriteFileEditPersistsSeenAcrossResume(t *testing.T) {
	in, repo, start, seen := newSeenFixture(t)
	stopErr := errors.New("interrupted")
	writeResp := &provider.Response{Items: []map[string]any{{
		"type": "function_call", "call_id": "call-write", "name": "write_file",
		"arguments": `{"path":"build/protected_edits_test.go","content":"package build\n\nfunc TestUpdated() {}\n"}`,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}
	env := &seenTrackingEnv{
		deliveryEnv: deliveryEnv{answers: []*provider.Response{writeResp}},
		boundaryFn: func(_ []any, done *Done) error {
			if done != nil {
				return stopErr
			}
			return nil
		},
	}
	_, err := (Independent{}).Review(context.Background(), in, env)
	if !errors.Is(err, stopErr) {
		t.Fatalf("got err %v, want %v", err, stopErr)
	}
	edited, err := repo.Tree(start, nil)
	if err != nil {
		t.Fatal(err)
	}
	if edited == seen {
		t.Fatal("expected build/protected_edits_test.go edit to change tree")
	}
	if len(env.saves) == 0 {
		t.Fatal("expected checkpoint to be saved")
	}
	last := env.saves[len(env.saves)-1]
	sess, err := DecodeSession(last.Session)
	if err != nil {
		t.Fatal(err)
	}
	if sess.Seen != edited {
		t.Fatalf("saved seen tree: got %q, want %q", sess.Seen, edited)
	}
	resumeIn := in
	resumeIn.Checkpoint = &last
	resumeEnv := &seenTrackingEnv{
		deliveryEnv: deliveryEnv{
			answers:  []*provider.Response{approval()},
			verifies: []verify.Pass{{N: 2, Clean: true, Green: true, Tree: edited}},
		},
	}
	res, err := (Independent{}).Resume(context.Background(), resumeIn, resumeEnv)
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if res.Record.Verdict != "approve" {
		t.Fatalf("verdict: got %q, want %q", res.Record.Verdict, "approve")
	}
	if res.Repairs != 0 {
		t.Fatalf("repairs: got %d, want 0", res.Repairs)
	}
	if slices.ContainsFunc(resumeEnv.progress, func(line string) bool {
		return strings.Contains(line, "changed after its contents were delivered")
	}) {
		t.Fatalf("unexpected delivery rejection in progress: %q", resumeEnv.progress)
	}
}
