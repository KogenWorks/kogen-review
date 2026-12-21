package review

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

// TestAttemptOfSumsAndDividesTheFigures pins the attempt's totals (the caller's figures before the
// review plus the review's) and the review's share of each (item review-account): unknown counts
// stay nil, a zero attempt figure gives a nil share and a zero Input.Attempt leaves the token totals nil.
func TestAttemptOfSumsAndDividesTheFigures(t *testing.T) {
	t.Parallel()
	spent := Spend{Requests: 2, Input: core.Count(3000), Cached: core.Count(1000), Output: core.Count(300), WallMS: 1000}
	cases := []struct {
		name    string
		before  Spend
		spent   Spend
		attempt Spend
		share   [5]any
	}{
		{"builder and review", Spend{Requests: 6, Input: core.Count(9000), Cached: core.Count(3000), Output: core.Count(1700), WallMS: 4000}, spent,
			Spend{Requests: 8, Input: core.Count(12000), Cached: core.Count(4000), Output: core.Count(2000), WallMS: 5000},
			[5]any{0.25, 0.25, 0.25, 0.15, 0.2}},
		{"no attempt before", Spend{}, spent,
			Spend{Requests: 2, WallMS: 1000},
			[5]any{1.0, nil, nil, nil, 1.0}},
		{"unknown review output", Spend{Requests: 1, Input: core.Count(10), Cached: core.Count(0), Output: core.Count(5), WallMS: 1},
			Spend{Requests: 1, Input: core.Count(10), Cached: core.Count(0), WallMS: 3},
			Spend{Requests: 2, Input: core.Count(20), Cached: core.Count(0), WallMS: 4},
			[5]any{0.5, 0.5, nil, nil, 0.75}},
		{"zero attempt figures", Spend{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0)}, Spend{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0)},
			Spend{Input: core.Count(0), Cached: core.Count(0), Output: core.Count(0)},
			[5]any{nil, nil, nil, nil, nil}},
	}
	for _, c := range cases {
		got, share := attemptOf(c.before, c.spent)
		if got.Requests != c.attempt.Requests || got.WallMS != c.attempt.WallMS ||
			deref(got.Input) != deref(c.attempt.Input) || deref(got.Cached) != deref(c.attempt.Cached) || deref(got.Output) != deref(c.attempt.Output) {
			t.Errorf("%s: attempt %+v, want %+v", c.name, got, c.attempt)
		}
		have := [5]any{deref(share.Requests), deref(share.Input), deref(share.Cached), deref(share.Output), deref(share.WallMS)}
		if have != c.share {
			t.Errorf("%s: share %v, want %v", c.name, have, c.share)
		}
	}
}

// Binary content and executable-bit repairs change a file without changing line totals.
func TestEffectOfBinaryAndModeOnlyRepairs(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"binary", "mode-only"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			repo := gitpkg.New(root, nil)
			run := func(args ...string) string {
				t.Helper()
				out, err := repo.OK(args...)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(out)
			}
			run("init", "-q")
			run("config", "core.filemode", "true")
			path := filepath.Join(root, "file")
			content := "unchanged text\n"
			if kind == "binary" {
				content = "before\x00binary\n"
			}
			if err := os.WriteFile(path, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
			run("add", "file")
			first := run("write-tree")
			if kind == "binary" {
				if err := os.WriteFile(path, []byte("after\x00binary\n"), 0644); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Chmod(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			run("add", "file")
			final := run("write-tree")
			if first == final {
				t.Fatal("repair did not change the tree")
			}
			effect := effectOf(Candidate{Root: root, Repo: repo}, first, Result{Pass: verify.Pass{Tree: final}}, nil, nil)
			got := [3]any{deref(effect.FilesChanged), deref(effect.LinesAdded), deref(effect.LinesDeleted)}
			if got != [3]any{1, 0, 0} {
				t.Fatalf("repair totals = %v, want [1 0 0]", got)
			}
		})
	}
}

type accountEventEnv struct {
	repo     *gitpkg.Repo
	start    string
	answers  []func() (*provider.Response, error)
	verifies []bool
	events   []map[string]any
	files    map[string]map[string]any
}

func (e *accountEventEnv) Request(_ context.Context, r Request) (*provider.Response, []any, error) {
	if len(e.answers) == 0 {
		return nil, nil, fmt.Errorf("no scripted answer left")
	}
	fn := e.answers[0]
	e.answers = e.answers[1:]
	resp, err := fn()
	if err != nil {
		return nil, nil, err
	}
	return resp, r.Input, nil
}
func (e *accountEventEnv) Prepare(_ string, m MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	in := []any{map[string]any{"role": "user", "content": m.Authority}}
	in = append(in, diagnostic...)
	return append(in, map[string]any{"role": "user", "content": m.Source}), nil
}
func (e *accountEventEnv) Unread([]any) ([]string, error) { return nil, nil }
func (e *accountEventEnv) Delivered([]any) error          { return nil }
func (e *accountEventEnv) Custody() error                 { return nil }
func (e *accountEventEnv) Prefill(_ project.Role, _ string, _, in []any) ([]any, error) {
	return in, nil
}
func (e *accountEventEnv) Verify(context.Context) (verify.Pass, error) {
	if len(e.verifies) == 0 {
		return verify.Pass{}, fmt.Errorf("no scripted verification left")
	}
	green := e.verifies[0]
	e.verifies = e.verifies[1:]
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	p := verify.Pass{N: 2, Clean: true, Green: green, Tree: tree, Model: verify.ModelNone}
	if !green {
		p.Failing = []string{"check:fixture"}
	}
	return p, nil
}
func (e *accountEventEnv) Feedback(verify.Pass, string) string { return "check fixture failed" }
func (e *accountEventEnv) BaselineIntact() error               { return nil }
func (e *accountEventEnv) Comparison() []string                { return nil }
func (e *accountEventEnv) Save(Checkpoint) error               { return nil }
func (e *accountEventEnv) Boundary([]any, *Done) error         { return nil }
func (e *accountEventEnv) Reviewed(core.ReviewRecord) error    { return nil }
func (e *accountEventEnv) Repaired() error                     { return nil }
func (e *accountEventEnv) Executor(*core.ExecutorState)        {}
func (e *accountEventEnv) Track() error                        { return nil }
func (e *accountEventEnv) Facts(string) error                  { return nil }
func (e *accountEventEnv) Progress(string)                     {}
func (e *accountEventEnv) Event(ev map[string]any)             { e.events = append(e.events, ev) }
func (e *accountEventEnv) Err() error                          { return nil }
func (e *accountEventEnv) Write(name string, data any) error {
	if e.files == nil {
		e.files = map[string]map[string]any{}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	e.files[name] = m
	return nil
}

func (e *accountEventEnv) eventsNamed(name string) []map[string]any {
	var out []map[string]any
	for _, ev := range e.events {
		if ev["event"] == name {
			out = append(out, ev)
		}
	}
	return out
}

func makeAccountFixture(t *testing.T) (root, start string, repo *gitpkg.Repo) {
	t.Helper()
	root = t.TempDir()
	const slug = "fixture"
	const intentText = "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n\nFixture intent.\n"
	write := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	numbered := func(prefix string, n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%s%d\n", prefix, i)
		}
		return b.String()
	}
	runGit("init", "-q", "-b", "main")
	write(".gitignore", ".kogen/local/\n")
	write(filepath.Join(project.IntentDir(slug), "intent.md"), intentText)
	write(project.FeaturePath(slug), "Feature: Fixture\n")
	write("app.txt", numbered("a", 10))
	write("lib.txt", numbered("l", 10))
	runGit("add", "-A")
	runGit("commit", "-q", "-m", "start")
	start = runGit("rev-parse", "HEAD")
	return root, start, gitpkg.New(root, nil)
}

func makeAccountInput(t *testing.T, root, start string, repo *gitpkg.Repo, num int, attempt Spend) Input {
	t.Helper()
	tree, err := repo.Tree(start, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := sys.New()
	const slug = "fixture"
	const intentText = "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n\nFixture intent.\n"
	return Input{
		Candidate: Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent: Intent{
			Slug:     slug,
			Text:     intentText,
			Approval: []byte(intentText),
			Role:     project.Role{Provider: "openai-compatible", Model: "scripted", Effort: "medium"},
		},
		Evidence: Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone}},
		Tools: Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Session: s, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: s.Getenv("HOME"),
		},
		Number:  num,
		Attempt: attempt,
	}
}

func toolCallResponse(id string, usage provider.Usage, calls ...map[string]any) func() (*provider.Response, error) {
	return func() (*provider.Response, error) {
		items := make([]map[string]any, 0, len(calls))
		for i, c := range calls {
			args, err := json.Marshal(c["args"])
			if err != nil {
				return nil, err
			}
			items = append(items, map[string]any{
				"type":      "function_call",
				"call_id":   fmt.Sprintf("%s-%d", id, i+1),
				"name":      c["name"],
				"arguments": string(args),
			})
		}
		return &provider.Response{Items: items, Usage: usage}, nil
	}
}

func assertReviewAccountEvent(t *testing.T, ev map[string]any, wantNum int, want *Account) {
	t.Helper()
	if want == nil {
		t.Fatalf("Result.Account is nil")
	}
	if got := ev["event"]; got != "review_account" {
		t.Errorf("event = %v, want %q", got, "review_account")
	}
	if got := ev["review"]; got != wantNum {
		t.Errorf("review = %v, want %d", got, wantNum)
	}
	if got := ev["spend"]; !reflect.DeepEqual(got, want.Review) {
		t.Errorf("spend = %#v, want %#v", got, want.Review)
	}
	if got := ev["attempt"]; !reflect.DeepEqual(got, want.Attempt) {
		t.Errorf("attempt = %#v, want %#v", got, want.Attempt)
	}
	if got := ev["share"]; !reflect.DeepEqual(got, want.Share) {
		t.Errorf("share = %#v, want %#v", got, want.Share)
	}
	if got := ev["repair_rounds"]; got != want.RepairRounds {
		t.Errorf("repair_rounds = %v, want %d", got, want.RepairRounds)
	}
	if got := ev["effect"]; !reflect.DeepEqual(got, want.Effect) {
		t.Errorf("effect = %#v, want %#v", got, want.Effect)
	}
}

func TestIndependentReviewEmitsReviewAccountEvent(t *testing.T) {
	t.Parallel()
	usage := provider.Usage{Input: 1500, Cached: 500, Output: 150}
	numbered := func(prefix string, n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%s%d\n", prefix, i)
		}
		return b.String()
	}

	t.Run("approval after one repair round", func(t *testing.T) {
		t.Parallel()
		root, start, repo := makeAccountFixture(t)
		attempt := Spend{Requests: 4, Input: core.Count(4000), Cached: core.Count(1000), Output: core.Count(500), WallMS: 2000}
		e := &accountEventEnv{
			repo:  repo,
			start: start,
			answers: []func() (*provider.Response, error){
				toolCallResponse("r1", usage,
					map[string]any{"name": "write_file", "args": map[string]any{"path": "app.txt", "content": numbered("a", 7) + numbered("new-a", 18)}},
					map[string]any{"name": "submit_review", "args": map[string]any{"verdict": "approve", "findings": []any{}}},
				),
				toolCallResponse("r2", usage,
					map[string]any{"name": "write_file", "args": map[string]any{"path": "lib.txt", "content": numbered("l", 8) + numbered("new-l", 12)}},
					map[string]any{"name": "submit_review", "args": map[string]any{"verdict": "approve", "findings": []any{}}},
				),
			},
			verifies: []bool{false, true},
		}
		res, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 1, attempt), e)
		if err != nil {
			t.Fatalf("Review error = %v, want nil", err)
		}
		evs := e.eventsNamed("review_account")
		if len(evs) != 1 {
			t.Fatalf("got %d review_account events, want 1", len(evs))
		}
		assertReviewAccountEvent(t, evs[0], 1, res.Account)
		if res.Account.RepairRounds != 1 || deref(res.Account.Effect.FilesChanged) != 2 || deref(res.Account.Effect.LinesAdded) != 30 || deref(res.Account.Effect.LinesDeleted) != 5 {
			t.Errorf("account effect/repairs = %+v, want repair_rounds=1 files=2 added=30 deleted=5", res.Account)
		}
		if res.Account.Review.Requests != 2 || deref(res.Account.Review.Input) != 3000 || deref(res.Account.Review.Cached) != 1000 || deref(res.Account.Review.Output) != 300 {
			t.Errorf("account spend = %+v, want requests=2 input=3000 cached=1000 output=300", res.Account.Review)
		}
		if got := len(e.eventsNamed("review")); got != 2 {
			t.Errorf("got %d review events, want 2", got)
		}
		rf, ok := e.files[File(1)]
		if !ok {
			t.Fatalf("%s was not written", File(1))
		}
		for _, k := range []string{"spend", "attempt", "share", "repair_rounds", "effect", "account"} {
			if _, exists := rf[k]; exists {
				t.Errorf("%s must not contain %q", File(1), k)
			}
		}
	})

	t.Run("blocking changes verdict", func(t *testing.T) {
		t.Parallel()
		root, start, repo := makeAccountFixture(t)
		e := &accountEventEnv{
			repo:  repo,
			start: start,
			answers: []func() (*provider.Response, error){
				toolCallResponse("r1", usage, map[string]any{
					"name": "submit_review",
					"args": map[string]any{
						"verdict":       "changes",
						"cannot_repair": "app.txt is protected",
						"findings":      []any{map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "app.txt is protected"}},
					},
				}),
			},
		}
		res, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 1, Spend{}), e)
		se, ok := sys.AsError(err)
		if !ok || se.Class != "candidate" || se.Reason != "review_blocked" {
			t.Fatalf("err = %v, want candidate/review_blocked", err)
		}
		evs := e.eventsNamed("review_account")
		if len(evs) != 1 {
			t.Fatalf("got %d review_account events, want 1", len(evs))
		}
		assertReviewAccountEvent(t, evs[0], 1, res.Account)
		if res.Account.Effect.Blockers != 1 || res.Account.Effect.FirstTreeGreen {
			t.Errorf("effect = %+v, want blockers=1 first_tree_green=false", res.Account.Effect)
		}
	})

	t.Run("invalid verdict without review file", func(t *testing.T) {
		t.Parallel()
		root, start, repo := makeAccountFixture(t)
		prose := func() (*provider.Response, error) {
			return &provider.Response{
				Items: []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": "looks fine"}}}},
				Usage: usage,
			}, nil
		}
		e := &accountEventEnv{repo: repo, start: start, answers: []func() (*provider.Response, error){prose, prose}}
		res, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 1, Spend{}), e)
		se, ok := sys.AsError(err)
		if !ok || se.Class != "candidate" || se.Reason != "review_invalid" {
			t.Fatalf("err = %v, want candidate/review_invalid", err)
		}
		if _, exists := e.files[File(1)]; exists {
			t.Fatalf("%s must not be written on invalid verdict", File(1))
		}
		evs := e.eventsNamed("review_account")
		if len(evs) != 1 {
			t.Fatalf("got %d review_account events, want 1", len(evs))
		}
		assertReviewAccountEvent(t, evs[0], 1, res.Account)
		if res.Account.Review.Requests != 2 || deref(res.Account.Review.Input) != 3000 {
			t.Errorf("spend = %+v, want requests=2 input=3000", res.Account.Review)
		}
	})

	t.Run("error stop after edit", func(t *testing.T) {
		t.Parallel()
		root, start, repo := makeAccountFixture(t)
		e := &accountEventEnv{
			repo:  repo,
			start: start,
			answers: []func() (*provider.Response, error){
				toolCallResponse("r1", usage,
					map[string]any{"name": "write_file", "args": map[string]any{"path": "app.txt", "content": numbered("a", 9) + "new-a1\nnew-a2\n"}},
				),
				func() (*provider.Response, error) {
					return nil, sys.Fail("provider", "scripted_failure", "upstream provider error", 1)
				},
			},
		}
		res, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 1, Spend{}), e)
		se, ok := sys.AsError(err)
		if !ok || se.Class != "provider" || se.Reason != "scripted_failure" {
			t.Fatalf("err = %v, want provider/scripted_failure", err)
		}
		if _, exists := e.files[File(1)]; exists {
			t.Fatalf("%s must not be written on error stop", File(1))
		}
		evs := e.eventsNamed("review_account")
		if len(evs) != 1 {
			t.Fatalf("got %d review_account events, want 1", len(evs))
		}
		assertReviewAccountEvent(t, evs[0], 1, res.Account)
		if res.Account.RepairRounds != 0 || deref(res.Account.Effect.FilesChanged) != 1 || deref(res.Account.Effect.LinesAdded) != 2 || deref(res.Account.Effect.LinesDeleted) != 1 {
			t.Errorf("effect/repairs = %+v, want repair_rounds=0 files=1 added=2 deleted=1", res.Account)
		}
	})

	t.Run("two reviews in one run", func(t *testing.T) {
		t.Parallel()
		root, start, repo := makeAccountFixture(t)
		approve := func(id string, u provider.Usage) func() (*provider.Response, error) {
			return toolCallResponse(id, u, map[string]any{"name": "submit_review", "args": map[string]any{"verdict": "approve", "findings": []any{}}})
		}
		e := &accountEventEnv{repo: repo, start: start}
		e.answers = []func() (*provider.Response, error){approve("r1", usage)}
		res1, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 1, Spend{}), e)
		if err != nil {
			t.Fatalf("review 1 error = %v, want nil", err)
		}
		e.answers = []func() (*provider.Response, error){approve("r2", provider.Usage{Input: 1200, Cached: 400, Output: 120})}
		res2, err := Independent{}.Review(context.Background(), makeAccountInput(t, root, start, repo, 2, Spend{}), e)
		if err != nil {
			t.Fatalf("review 2 error = %v, want nil", err)
		}
		evs := e.eventsNamed("review_account")
		if len(evs) != 2 {
			t.Fatalf("got %d review_account events, want 2", len(evs))
		}
		assertReviewAccountEvent(t, evs[0], 1, res1.Account)
		assertReviewAccountEvent(t, evs[1], 2, res2.Account)
	})
}
