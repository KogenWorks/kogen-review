package review

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

type repairReturnEnv struct {
	root     string
	start    string
	repo     *gitpkg.Repo
	requests int
	verifies int
	repaired int
	editEach bool
	saved    []Checkpoint
}

func (e *repairReturnEnv) Request(_ context.Context, r Request) (*provider.Response, []any, error) {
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

func (e *repairReturnEnv) Prepare(_ string, m MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}

func (e *repairReturnEnv) Unread([]any) ([]string, error) { return nil, nil }
func (e *repairReturnEnv) Delivered([]any) error          { return nil }
func (e *repairReturnEnv) Prefill(_ project.Role, _ string, _ []any, input []any) ([]any, error) {
	return input, nil
}
func (e *repairReturnEnv) Custody() error { return nil }
func (e *repairReturnEnv) Verify(context.Context) (verify.Pass, error) {
	e.verifies++
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	return verify.Pass{N: e.verifies + 1, Clean: true, Green: true, Tree: tree}, nil
}
func (e *repairReturnEnv) Feedback(_ verify.Pass, _ string) string { return "failed" }
func (e *repairReturnEnv) BaselineIntact() error                   { return nil }
func (e *repairReturnEnv) Comparison() []string                    { return nil }
func (e *repairReturnEnv) Save(c Checkpoint) error                 { e.saved = append(e.saved, c); return nil }
func (e *repairReturnEnv) Boundary([]any, *Done) error             { return nil }
func (e *repairReturnEnv) Reviewed(core.ReviewRecord) error        { return nil }
func (e *repairReturnEnv) Repaired() error                         { e.repaired++; return nil }
func (e *repairReturnEnv) Executor(*core.ExecutorState)            {}
func (e *repairReturnEnv) Track() error                            { return nil }
func (e *repairReturnEnv) Facts(string) error                      { return nil }
func (e *repairReturnEnv) Progress(string)                         {}
func (e *repairReturnEnv) Event(map[string]any)                    {}
func (e *repairReturnEnv) Write(string, any) error                 { return nil }
func (e *repairReturnEnv) Err() error                              { return nil }

func gitRepairReturn(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeRepairReturnFile(t *testing.T, path, text string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(text), perm); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestScreenReviewRepairReturnBeforeBlocking(t *testing.T) {
	cases := []struct {
		name               string
		screen             bool
		editEach           bool
		wantRequests       int
		wantVerifies       int
		wantRepairs        int
		wantRepairedCalls  int
		wantReturnedRepair bool
	}{
		{
			name:               "screen review repair returned once before blocking",
			screen:             true,
			editEach:           true,
			wantRequests:       2,
			wantVerifies:       1,
			wantRepairs:        1,
			wantRepairedCalls:  1,
			wantReturnedRepair: true,
		},
		{
			name:               "screen review changes without repair blocks immediately",
			screen:             true,
			editEach:           false,
			wantRequests:       1,
			wantVerifies:       0,
			wantRepairs:        0,
			wantRepairedCalls:  0,
			wantReturnedRepair: false,
		},
		{
			name:               "non-screen review with edit blocks immediately",
			screen:             false,
			editEach:           true,
			wantRequests:       1,
			wantVerifies:       0,
			wantRepairs:        0,
			wantRepairedCalls:  0,
			wantReturnedRepair: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			runDir := t.TempDir()
			writeRepairReturnFile(t, filepath.Join(root, ".gitignore"), ".kogen/local/\n", 0o644)
			writeRepairReturnFile(t, filepath.Join(root, "app.txt"), "start\n", 0o644)
			writeRepairReturnFile(t, filepath.Join(root, project.FeaturePath("fixture")), "Feature: Fixture\n", 0o644)
			if tc.screen {
				writeRepairReturnFile(t, filepath.Join(root, "scripts", "screen"), "#!/bin/sh\nexit 0\n", 0o755)
			}
			gitRepairReturn(t, root, "init", "-q", "-b", "main")
			gitRepairReturn(t, root, "config", "user.email", "test@example.com")
			gitRepairReturn(t, root, "config", "user.name", "Test")
			gitRepairReturn(t, root, "add", "-A")
			gitRepairReturn(t, root, "commit", "-q", "-m", "start")
			start := gitRepairReturn(t, root, "rev-parse", "HEAD")
			writeRepairReturnFile(t, filepath.Join(root, "app.txt"), "candidate\n", 0o644)
			repo := gitpkg.New(root, nil)
			tree, err := repo.Tree(start, nil)
			if err != nil {
				t.Fatalf("repo.Tree: %v", err)
			}

			intentText := "# Fixture\n\nSlug: fixture\n"
			if tc.screen {
				intentText += "\n```kogen-design-reference\n" +
					`[{"file":"design/a.png","sha256":"abc","governs":"Main","capture":"a.png"}]` +
					"\n```\n"
			}

			env := &repairReturnEnv{
				root:     root,
				start:    start,
				repo:     repo,
				editEach: tc.editEach,
			}
			in := Input{
				Candidate: Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
				Intent:    Intent{Slug: "fixture", Text: intentText, Role: project.Role{Provider: "chatgpt", Model: "test-model", Effort: "low"}},
				Evidence:  Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree}},
				Tools: Tools{
					Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
					Record: func(tools.Call, tools.Output) map[string]any { return nil },
				},
				Number: 1,
				Run:    Run{ID: "run-1", Dir: runDir},
			}

			res, rerr := Independent{}.Review(context.Background(), in, env)
			se, ok := sys.AsError(rerr)
			if !ok || se.Class != "candidate" || se.Reason != "review_blocked" {
				t.Fatalf("error: got %v, want candidate/review_blocked", rerr)
			}
			if env.requests != tc.wantRequests {
				t.Fatalf("requests: got %d, want %d", env.requests, tc.wantRequests)
			}
			if env.verifies != tc.wantVerifies {
				t.Fatalf("verifies: got %d, want %d", env.verifies, tc.wantVerifies)
			}
			if res.Repairs != tc.wantRepairs {
				t.Fatalf("repairs: got %d, want %d", res.Repairs, tc.wantRepairs)
			}
			if env.repaired != tc.wantRepairedCalls {
				t.Fatalf("repaired calls: got %d, want %d", env.repaired, tc.wantRepairedCalls)
			}
			if len(env.saved) == 0 {
				t.Fatalf("saved checkpoints: got 0, want > 0")
			}
			last, err := DecodeSession(env.saved[len(env.saved)-1].Session)
			if err != nil {
				t.Fatalf("DecodeSession: %v", err)
			}
			if last.ReturnedRepair != tc.wantReturnedRepair {
				t.Fatalf("ReturnedRepair: got %v, want %v", last.ReturnedRepair, tc.wantReturnedRepair)
			}
		})
	}
}
