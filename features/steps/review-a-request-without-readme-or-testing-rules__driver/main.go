//go:build acceptance_driver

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
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	requestIntentText = "# Fix bug\n\nSlug: test\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\nFix the bug.\n"
	otherIntentText   = "# Fix bug\n\nSlug: test\nModel: not applicable — no meaningful state\nAcceptance:\n\n## Decisions\n- Keep it simple. (source: request)\n"
	quotedFencesBody  = "Quoted design reference:\n\n```kogen-design-reference\n[{\"file\":\"design/a.png\",\"sha256\":\"refhash\",\"governs\":\"Header\",\"capture\":\"a.png\"}]\n```\n\nQuoted locked copy:\n\n```kogen-locked-copy\n[{\"requirement\":\"R1\",\"surface\":\"dialog\",\"copy\":\"Pay\",\"role\":\"button\",\"name\":\"Pay\"}]\n```\n"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: driver <case>\n")
		os.Exit(2)
	}
	var out any
	var err error
	switch os.Args[1] {
	case "is-request-intent":
		out = runIsRequestIntent()
	case "authority":
		out, err = runAuthority()
	case "quoted-fences":
		out, err = runQuotedFences()
	case "external-brief":
		out, err = runExternalBrief()
	default:
		fmt.Fprintf(os.Stderr, "unknown case %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	b, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
	fmt.Println(string(b))
}

func runIsRequestIntent() map[string]bool {
	return map[string]bool{
		"valid":                   review.IsRequestIntent(requestIntentText),
		"valid_crlf":              review.IsRequestIntent(strings.ReplaceAll(requestIntentText, "\n", "\r\n")),
		"model_after_h2":          review.IsRequestIntent("# Fix bug\n\nSlug: test\n\n## Request\nModel: not applicable — the request is the whole contract\n"),
		"missing_request_section": review.IsRequestIntent("# Fix bug\n\nSlug: test\nModel: not applicable — the request is the whole contract\n\n## Decisions\n- D1\n"),
		"different_model_line":    review.IsRequestIntent("# Fix bug\n\nSlug: test\nModel: not applicable — no meaningful state\n\n## Request\nFix it.\n"),
		"quint_model":             review.IsRequestIntent("# Fix bug\n\nSlug: test\nModel: .kogen/intents/test/model.qnt invariants=Inv seed=1 samples=10 steps=10\n\n## Request\nFix it.\n"),
	}
}

func makeRepo(files map[string]string) (string, string, string, error) {
	root, err := os.MkdirTemp("", "kogen-review-driver-*")
	if err != nil {
		return "", "", "", err
	}
	runGit := func(args ...string) (string, error) {
		c := exec.Command("git", args...)
		c.Dir = root
		c.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		)
		b, e := c.CombinedOutput()
		if e != nil {
			return "", fmt.Errorf("git %v: %s: %w", args, b, e)
		}
		return strings.TrimSpace(string(b)), nil
	}
	write := func(rel, content string, mode os.FileMode) error {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if e := os.MkdirAll(filepath.Dir(p), 0o755); e != nil {
			return e
		}
		return os.WriteFile(p, []byte(content), mode)
	}
	if _, err := runGit("init", "-q"); err != nil {
		return root, "", "", err
	}
	if err := write(".gitignore", ".kogen/local/\n", 0o644); err != nil {
		return root, "", "", err
	}
	if err := write("README.md", "PROJECT_README_MARKER\n", 0o644); err != nil {
		return root, "", "", err
	}
	if err := write("app.txt", "before\n", 0o644); err != nil {
		return root, "", "", err
	}
	for rel, content := range files {
		mode := os.FileMode(0o644)
		if rel == "scripts/screen" {
			mode = 0o755
		}
		if err := write(rel, content, mode); err != nil {
			return root, "", "", err
		}
	}
	if _, err := runGit("add", "-A"); err != nil {
		return root, "", "", err
	}
	if _, err := runGit("commit", "-qm", "start"); err != nil {
		return root, "", "", err
	}
	start, err := runGit("rev-parse", "HEAD")
	if err != nil {
		return root, "", "", err
	}
	if err := write("app.txt", "after\n", 0o644); err != nil {
		return root, "", "", err
	}
	if _, err := runGit("add", "-A"); err != nil {
		return root, "", "", err
	}
	if _, err := runGit("commit", "-qm", "candidate"); err != nil {
		return root, "", "", err
	}
	tree, err := runGit("rev-parse", "HEAD^{tree}")
	return root, start, tree, err
}

func authoritySummary(a string) map[string]bool {
	return map[string]bool{
		"has_readme_heading":      strings.Contains(a, "# Project instructions (README.md)"),
		"has_readme_body":         strings.Contains(a, "PROJECT_README_MARKER"),
		"has_testing_rules":       strings.Contains(a, "# Testing rules (docs/testing-rules.md)"),
		"has_acceptance_heading":  strings.Contains(a, "# acceptance.feature"),
		"has_pure_removal_notice": strings.Contains(a, "This Intent has no acceptance scenarios: it is a pure removal verified by its one-time proofs."),
		"has_feature_body":        strings.Contains(a, "Feature: Custom"),
		"has_intent_heading":      strings.Contains(a, "# Intent"),
		"has_protected_heading":   strings.Contains(a, "# Protected paths and configured commands"),
	}
}

func runAuthority() (map[string]any, error) {
	root1, start1, tree1, err := makeRepo(nil)
	defer os.RemoveAll(root1)
	if err != nil {
		return nil, err
	}
	c1 := review.Candidate{Root: root1, Repo: gitpkg.New(root1, nil), Start: start1, Tree: tree1}
	mReq, err := review.MaterialOf(review.Input{
		Candidate: c1,
		Intent:    review.Intent{Slug: "test", Text: requestIntentText},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree1, Green: true, Clean: true}},
	})
	if err != nil {
		return nil, err
	}
	mOther, err := review.MaterialOf(review.Input{
		Candidate: c1,
		Intent:    review.Intent{Slug: "test", Text: otherIntentText},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree1, Green: true, Clean: true}},
	})
	if err != nil {
		return nil, err
	}

	root2, start2, tree2, err := makeRepo(map[string]string{
		".kogen/intents/test/acceptance.feature": "Feature: Custom\n",
	})
	defer os.RemoveAll(root2)
	if err != nil {
		return nil, err
	}
	c2 := review.Candidate{Root: root2, Repo: gitpkg.New(root2, nil), Start: start2, Tree: tree2}
	mReqFeat, err := review.MaterialOf(review.Input{
		Candidate: c2,
		Intent:    review.Intent{Slug: "test", Text: requestIntentText},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree2, Green: true, Clean: true}},
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"request_no_feature":   authoritySummary(mReq.Authority),
		"request_with_feature": authoritySummary(mReqFeat.Authority),
		"other_no_feature":     authoritySummary(mOther.Authority),
	}, nil
}

type stubEnv struct{}

func (stubEnv) Request(context.Context, review.Request) (*provider.Response, []any, error) {
	return nil, nil, nil
}
func (stubEnv) Prepare(string, review.MaterialSet, project.Role, string, []any, []any) ([]any, error) {
	return nil, nil
}
func (stubEnv) Unread([]any) ([]string, error)                            { return nil, nil }
func (stubEnv) Delivered([]any) error                                     { return nil }
func (stubEnv) Prefill(project.Role, string, []any, []any) ([]any, error) { return nil, nil }
func (stubEnv) Custody() error                                            { return nil }
func (stubEnv) Verify(context.Context) (verify.Pass, error)               { return verify.Pass{}, nil }
func (stubEnv) Feedback(verify.Pass, string) string                       { return "" }
func (stubEnv) BaselineIntact() error                                     { return nil }
func (stubEnv) Comparison() []string                                      { return nil }
func (stubEnv) Save(review.Checkpoint) error                              { return nil }
func (stubEnv) Boundary([]any, *review.Done) error                        { return nil }
func (stubEnv) Reviewed(core.ReviewRecord) error                          { return nil }
func (stubEnv) Repaired() error                                           { return nil }
func (stubEnv) Executor(*core.ExecutorState)                              {}
func (stubEnv) Track() error                                              { return nil }
func (stubEnv) Facts(string) error                                        { return nil }
func (stubEnv) Progress(string)                                           {}
func (stubEnv) Event(map[string]any)                                      {}
func (stubEnv) Write(string, any) error                                   { return nil }
func (stubEnv) Err() error                                                { return nil }

func runQuotedFences() (map[string]any, error) {
	root, start, tree, err := makeRepo(map[string]string{
		"scripts/screen": "#!/bin/sh\nexit 0\n",
	})
	defer os.RemoveAll(root)
	if err != nil {
		return nil, err
	}
	c := review.Candidate{Root: root, Repo: gitpkg.New(root, nil), Start: start, Tree: tree}
	check := func(intentText string) (map[string]any, error) {
		in := review.Input{
			Candidate: c,
			Intent:    review.Intent{Slug: "test", Text: intentText},
			Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}},
			Number:    1,
			Run:       review.Run{ID: "run-1", Dir: filepath.Join(root, ".kogen/local/runs/run-1")},
		}
		m, err := review.MaterialOf(in)
		if err != nil {
			return nil, err
		}
		_, problems, err := review.Validate(in, stubEnv{}, map[string]any{"verdict": "approve", "findings": []any{}}, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"has_design_guidance": strings.Contains(m.Authority, "design_references"),
			"has_screen_review":   strings.Contains(m.Authority, "# Screen review"),
			"has_locked_guidance": strings.Contains(m.Authority, "For each explicit kogen-locked-copy obligation"),
			"problems_count":      len(problems),
		}, nil
	}
	reqRes, err := check(requestIntentText + "\n" + quotedFencesBody)
	if err != nil {
		return nil, err
	}
	otherRes, err := check(otherIntentText + "\n" + quotedFencesBody)
	if err != nil {
		return nil, err
	}
	return map[string]any{"request": reqRes, "other": otherRes}, nil
}

type fakeSession struct {
	id string
}

func (s *fakeSession) Round(context.Context, executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{
		Ending:     executor.EndFinish,
		Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`),
		Usage:      executor.Usage{Input: core.Count(10), Output: core.Count(5), State: executor.UsageComplete, Source: executor.UsageHarness},
		Handle:     executor.Handle{SessionID: s.id, Version: "1.0"},
	}, nil
}
func (s *fakeSession) Handle() executor.Handle {
	return executor.Handle{SessionID: s.id, Version: "1.0", Resume: executor.ResumeNone}
}
func (s *fakeSession) Close() error { return nil }

type fakeExecutor struct {
	measured []executor.Brief
	started  []executor.Brief
	seq      int
}

func (f *fakeExecutor) Describe() executor.Descriptor {
	return executor.Descriptor{
		Name: "fake",
		RoleCapabilities: map[string]executor.RoleCapabilities{
			executor.RoleReview: {Resume: executor.ResumeNone, Usage: executor.UsageHarness, Structured: true, MaxRounds: 2},
		},
	}
}

func (f *fakeExecutor) FirstPromptBytes(_ string, brief executor.Brief) int {
	f.measured = append(f.measured, brief)
	return len(brief.Stable) + len(brief.Dynamic)
}

func (f *fakeExecutor) Start(_ context.Context, task executor.Task, _ executor.Sink) (executor.Session, error) {
	f.started = append(f.started, task.Brief)
	f.seq++
	return &fakeSession{id: fmt.Sprintf("sess-%d", f.seq)}, nil
}

func runExternalBrief() (map[string]any, error) {
	root, start, tree, err := makeRepo(nil)
	defer os.RemoveAll(root)
	if err != nil {
		return nil, err
	}
	runRoot, err := os.MkdirTemp("", "kogen-review-runs-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(runRoot)
	c := review.Candidate{Root: root, Repo: gitpkg.New(root, nil), Start: start, Tree: tree}
	runOne := func(intentText, runID string) (map[string]any, error) {
		fx := &fakeExecutor{}
		in := review.Input{
			Candidate: c,
			Intent:    review.Intent{Slug: "test", Text: intentText, Role: project.Role{Provider: "claude", Model: "test", Effort: "low"}},
			Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}},
			Tools: review.Tools{
				Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
					return sess.Round(ctx, in)
				},
			},
			Number: 1,
			Run:    review.Run{ID: runID, Dir: filepath.Join(runRoot, runID)},
		}
		res, err := review.NewExternal(fx, fx.Describe(), 2).Review(context.Background(), in, stubEnv{})
		if err != nil {
			return nil, err
		}
		if len(fx.measured) == 0 || len(fx.started) == 0 {
			return nil, fmt.Errorf("expected measured and started briefs, got %d and %d", len(fx.measured), len(fx.started))
		}
		return map[string]any{
			"measured_lean": fx.measured[0].Lean,
			"started_lean":  fx.started[0].Lean,
			"verdict":       res.Record.Verdict,
		}, nil
	}
	reqRes, err := runOne(requestIntentText, "run-req")
	if err != nil {
		return nil, err
	}
	otherRes, err := runOne(otherIntentText, "run-other")
	if err != nil {
		return nil, err
	}
	return map[string]any{"request": reqRes, "other": otherRes}, nil
}
