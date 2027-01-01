package review

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

type committedIntentEnv struct {
	dir      string
	requests int
	approve  bool
}

func (e *committedIntentEnv) Prepare(_ string, m MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *committedIntentEnv) Request(_ context.Context, r Request) (*provider.Response, []any, error) {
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
				"name":      SubmitReviewTool,
				"arguments": `{"verdict":"approve","findings":[]}`,
			},
		},
	}, r.Input, nil
}

func (e *committedIntentEnv) Unread([]any) ([]string, error) { return nil, nil }
func (e *committedIntentEnv) Delivered([]any) error          { return nil }
func (e *committedIntentEnv) Prefill(_ project.Role, _ string, _, in []any) ([]any, error) {
	return in, nil
}
func (e *committedIntentEnv) Custody() error { return nil }
func (e *committedIntentEnv) Verify(context.Context) (verify.Pass, error) {
	return verify.Pass{}, fmt.Errorf("unexpected verify")
}
func (e *committedIntentEnv) Feedback(verify.Pass, string) string { return "" }
func (e *committedIntentEnv) BaselineIntact() error               { return nil }
func (e *committedIntentEnv) Comparison() []string                { return nil }
func (e *committedIntentEnv) Save(Checkpoint) error               { return nil }
func (e *committedIntentEnv) Boundary([]any, *Done) error         { return nil }
func (e *committedIntentEnv) Reviewed(core.ReviewRecord) error    { return nil }
func (e *committedIntentEnv) Repaired() error                     { return nil }
func (e *committedIntentEnv) Executor(*core.ExecutorState)        {}
func (e *committedIntentEnv) Track() error                        { return nil }
func (e *committedIntentEnv) Facts(string) error                  { return nil }
func (e *committedIntentEnv) Progress(string)                     {}
func (e *committedIntentEnv) Event(map[string]any)                {}
func (e *committedIntentEnv) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}
func (e *committedIntentEnv) Err() error { return nil }

type committedIntentExecutor struct {
	starts int
}

func (x *committedIntentExecutor) Describe() executor.Descriptor {
	return executor.Descriptor{
		Name:     "fixture-executor",
		Contract: "1",
		Version:  "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{
			executor.RoleReview: {},
		},
	}
}

func (x *committedIntentExecutor) Start(context.Context, executor.Task, executor.Sink) (executor.Session, error) {
	x.starts++
	return nil, fmt.Errorf("unexpected executor start")
}

func gitRunTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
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
		t.Fatalf("git %v: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func writeFileTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setupCommittedIntentRepo(t *testing.T, startFiles, candidateFiles map[string]string, deleteFiles []string) Input {
	t.Helper()
	root := t.TempDir()
	runDir := t.TempDir()

	gitRunTest(t, root, "init", "-q", "-b", "main")
	writeFileTest(t, filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	writeFileTest(t, filepath.Join(root, "app.txt"), "start\n")
	writeFileTest(t, filepath.Join(root, ".kogen/intents/fixture/acceptance.feature"), "Feature: Fixture\n")
	for rel, content := range startFiles {
		writeFileTest(t, filepath.Join(root, rel), content)
	}
	gitRunTest(t, root, "add", "-A")
	gitRunTest(t, root, "commit", "-q", "-m", "start")
	start := gitRunTest(t, root, "rev-parse", "HEAD")

	for rel, content := range candidateFiles {
		writeFileTest(t, filepath.Join(root, rel), content)
	}
	for _, rel := range deleteFiles {
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	gitRunTest(t, root, "add", "-A")
	gitRunTest(t, root, "commit", "-q", "-m", "candidate")
	tree := gitRunTest(t, root, "rev-parse", "HEAD^{tree}")

	return Input{
		Candidate: Candidate{
			Root:  root,
			Repo:  git.New(root, nil),
			Start: start,
			Tree:  tree,
		},
		Intent: Intent{
			Slug: "fixture",
			Text: "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n",
			Role: project.Role{Provider: "chatgpt", Model: "fixture-model", Effort: "medium"},
		},
		Evidence: Evidence{
			Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree},
		},
		Tools: Tools{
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
		Run:    Run{ID: "unit-run", Dir: runDir},
	}
}

func assertBlockedCommittedIntent(t *testing.T, res Result, err error, wantPath string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want candidate/review_blocked")
	}
	se, ok := sys.AsError(err)
	if !ok {
		t.Fatalf("got non-sys error %T: %v", err, err)
	}
	if se.Class != "candidate" || se.Reason != "review_blocked" {
		t.Fatalf("got %s/%s, want candidate/review_blocked", se.Class, se.Reason)
	}
	if res.Record.Verdict != "changes" {
		t.Fatalf("got verdict %q, want %q", res.Record.Verdict, "changes")
	}
	found := false
	for _, f := range res.Record.Findings {
		if f["severity"] == "blocking" && f["path"] == wantPath && f["line"] == 1 {
			msg, _ := f["message"].(string)
			if strings.Contains(msg, wantPath) {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("got findings %#v, want blocking finding for %s at line 1", res.Record.Findings, wantPath)
	}
}

func TestCommittedIntentBlocking(t *testing.T) {
	cases := []struct {
		name      string
		start     map[string]string
		candidate map[string]string
		deleted   []string
		external  bool
		wantPath  string
		wantBlock bool
	}{
		{
			name:      "Native review blocks an added intent path",
			candidate: map[string]string{".kogen/intents/sample/notes.md": "added\n"},
			wantPath:  ".kogen/intents/sample/notes.md",
			wantBlock: true,
		},
		{
			name:      "Native review blocks a modified intent path",
			start:     map[string]string{".kogen/intents/sample/notes.md": "historical\n"},
			candidate: map[string]string{".kogen/intents/sample/notes.md": "modified\n"},
			wantPath:  ".kogen/intents/sample/notes.md",
			wantBlock: true,
		},
		{
			name:      "Native review approves a clean candidate without intent path changes",
			start:     map[string]string{".kogen/intents/sample/notes.md": "historical\n", ".kogen/intents/old/notes.md": "removed\n"},
			candidate: map[string]string{"app.txt": "updated\n"},
			deleted:   []string{".kogen/intents/old/notes.md"},
			wantBlock: false,
		},
		{
			name:      "Native review blocks the reviewed Intent's own added package",
			candidate: map[string]string{".kogen/intents/fixture/notes.md": "added\n"},
			wantPath:  ".kogen/intents/fixture/notes.md",
			wantBlock: true,
		},
		{
			name:      "Native review blocks the reviewed Intent's own modified package",
			start:     map[string]string{".kogen/intents/fixture/notes.md": "start\n"},
			candidate: map[string]string{".kogen/intents/fixture/notes.md": "modified\n"},
			wantPath:  ".kogen/intents/fixture/notes.md",
			wantBlock: true,
		},
		{
			name:      "Native review blocks a package whose slug only starts with the reviewed slug",
			candidate: map[string]string{".kogen/intents/fixture-other/notes.md": "added\n"},
			wantPath:  ".kogen/intents/fixture-other/notes.md",
			wantBlock: true,
		},
		{
			name:      "External review blocks an added intent path before starting a session",
			candidate: map[string]string{".kogen/intents/sample/notes.md": "added\n"},
			external:  true,
			wantPath:  ".kogen/intents/sample/notes.md",
			wantBlock: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := setupCommittedIntentRepo(t, tc.start, tc.candidate, tc.deleted)
			env := &committedIntentEnv{dir: in.Run.Dir, approve: !tc.wantBlock}
			execFake := &committedIntentExecutor{}

			var (
				res Result
				err error
			)
			if tc.external {
				r := NewExternal(execFake, execFake.Describe(), 2)
				res, err = r.Review(context.Background(), in, env)
			} else {
				res, err = Independent{}.Review(context.Background(), in, env)
			}

			if tc.wantBlock {
				assertBlockedCommittedIntent(t, res, err, tc.wantPath)
				if tc.external {
					if execFake.starts != 0 {
						t.Fatalf("got %d executor starts, want 0", execFake.starts)
					}
				} else {
					if env.requests != 0 {
						t.Fatalf("got %d model requests, want 0", env.requests)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("got unexpected error: %v", err)
			}
			if res.Record.Verdict != "approve" {
				t.Fatalf("got verdict %q, want %q", res.Record.Verdict, "approve")
			}
			for _, f := range res.Record.Findings {
				if f["severity"] == "blocking" {
					t.Fatalf("got unexpected blocking finding: %#v", f)
				}
			}
		})
	}
}
