// Command driver runs one or more scripted Independent.Review calls against a temporary Git
// checkout with a capturing Env and prints one JSON observation on stdout.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type reviewPlan struct {
	Number  int               `json:"number"`
	Usage   map[string]int    `json:"usage"`
	Attempt *review.Spend     `json:"attempt,omitempty"`
	Answers []json.RawMessage `json:"answers"`
	Verify  []string          `json:"verify,omitempty"`
}

type plan struct {
	Start   map[string]string `json:"start"`
	Files   map[string]string `json:"files"`
	Reviews []reviewPlan      `json:"reviews"`
}

type env struct {
	repo     *git.Repo
	start    string
	dir      string
	usage    map[string]int
	answers  []json.RawMessage
	verify   []string
	requests int
	verified int
	events   []map[string]any
}

func (e *env) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	e.requests++
	if len(e.answers) == 0 {
		return nil, nil, fmt.Errorf("no scripted answer for request %d", e.requests)
	}
	raw := e.answers[0]
	e.answers = e.answers[1:]

	var ctrl struct {
		Error string `json:"error"`
		Prose string `json:"prose"`
	}
	if json.Unmarshal(raw, &ctrl) == nil {
		if ctrl.Error != "" {
			return nil, nil, sys.Fail("provider", "scripted_failure", ctrl.Error, 1)
		}
		if ctrl.Prose != "" {
			u := e.usage
			return &provider.Response{
				Items: []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": ctrl.Prose}}}},
				Usage: provider.Usage{Input: u["input"], Cached: u["cached"], Output: u["output"]},
			}, r.Input, nil
		}
	}

	var calls []struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	}
	if err := json.Unmarshal(raw, &calls); err != nil {
		return nil, nil, fmt.Errorf("answer %d is not a valid control or tool-call list: %v", e.requests, err)
	}
	items := make([]map[string]any, 0, len(calls))
	for i, c := range calls {
		args, err := json.Marshal(c.Args)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, map[string]any{
			"type":      "function_call",
			"call_id":   fmt.Sprintf("call-%d-%d", e.requests, i+1),
			"name":      c.Name,
			"arguments": string(args),
		})
	}
	u := e.usage
	return &provider.Response{
		Items: items,
		Usage: provider.Usage{Input: u["input"], Cached: u["cached"], Output: u["output"]},
	}, r.Input, nil
}

func (e *env) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, diagnostic []any) ([]any, error) {
	input := []any{map[string]any{"role": "user", "content": m.Authority}}
	input = append(input, diagnostic...)
	return append(input, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *env) Unread([]any) ([]string, error) { return nil, nil }
func (e *env) Delivered([]any) error          { return nil }
func (e *env) Custody() error                 { return nil }
func (e *env) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) {
	return input, nil
}

func (e *env) Verify(context.Context) (verify.Pass, error) {
	e.verified++
	if e.verified > len(e.verify) {
		return verify.Pass{}, fmt.Errorf("no scripted verification result %d", e.verified)
	}
	tree, err := e.repo.Tree(e.start, nil)
	if err != nil {
		return verify.Pass{}, err
	}
	p := verify.Pass{N: 1 + e.verified, Clean: true, Green: e.verify[e.verified-1] == "green", Tree: tree, Model: verify.ModelNone}
	if !p.Green {
		p.Failing = []string{"check:fixture"}
	}
	return p, nil
}

func (e *env) Feedback(verify.Pass, string) string { return "check fixture failed" }
func (e *env) BaselineIntact() error               { return nil }
func (e *env) Comparison() []string                { return nil }
func (e *env) Save(review.Checkpoint) error        { return nil }
func (e *env) Boundary([]any, *review.Done) error  { return nil }
func (e *env) Reviewed(core.ReviewRecord) error    { return nil }
func (e *env) Repaired() error                     { return nil }
func (e *env) Executor(*core.ExecutorState)        {}
func (e *env) Track() error                        { return nil }
func (e *env) Facts(string) error                  { return nil }
func (e *env) Progress(string)                     {}
func (e *env) Event(ev map[string]any)             { e.events = append(e.events, ev) }
func (e *env) Err() error                          { return nil }
func (e *env) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

var _ review.Env = (*env)(nil)

func runGit(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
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

func ending(res review.Result, err error) (string, string) {
	if err == nil {
		return res.Record.Verdict, ""
	}
	se, ok := sys.AsError(err)
	if !ok {
		return "error", "error/" + err.Error()
	}
	stop := se.Class + "/" + se.Reason
	switch stop {
	case "candidate/review_blocked":
		return "changes", stop
	case "candidate/review_invalid":
		return "invalid", stop
	default:
		return "error", stop
	}
}

type reviewResult struct {
	Number     int             `json:"number"`
	Verdict    string          `json:"verdict"`
	Stop       string          `json:"stop"`
	Requests   int             `json:"requests"`
	Account    *review.Account `json:"account"`
	ReviewFile map[string]any  `json:"review_file"`
}

type observation struct {
	Reviews       []reviewResult   `json:"reviews"`
	AccountEvents []map[string]any `json:"account_events"`
	ReviewEvents  []map[string]any `json:"review_events"`
}

func main() {
	sys.MaybeSupervise(os.Args[1:])
	sys.EnableSupervisor()
	if err := drive(); err != nil {
		fmt.Fprintln(os.Stderr, "driver: "+err.Error())
		os.Exit(1)
	}
}

func drive() error {
	var p plan
	if err := json.NewDecoder(os.Stdin).Decode(&p); err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "review-account-checkout-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)

	runDir, err := os.MkdirTemp("", "review-account-run-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(runDir)

	const slug = "fixture"
	const intentText = "# Fixture\n\nSlug: fixture\nModel: not applicable — fixture\nAcceptance:\n- .kogen/intents/fixture/acceptance.feature\n\nFixture intent.\n"
	runGit(root, "init", "-q", "-b", "main")
	writeFile(filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	writeFile(filepath.Join(root, project.IntentDir(slug), "intent.md"), intentText)
	writeFile(filepath.Join(root, project.FeaturePath(slug)), "Feature: Fixture\n")
	for rel, content := range p.Start {
		writeFile(filepath.Join(root, rel), content)
	}
	runGit(root, "add", "-A")
	runGit(root, "commit", "-q", "-m", "start")
	start := runGit(root, "rev-parse", "HEAD")

	for rel, content := range p.Files {
		writeFile(filepath.Join(root, rel), content)
	}

	repo := git.New(root, nil)
	s := sys.New()
	s.Stdout = os.Stderr

	e := &env{repo: repo, start: start, dir: runDir}
	var results []reviewResult

	for _, rp := range p.Reviews {
		tree, err := repo.Tree(start, nil)
		if err != nil {
			return err
		}
		e.usage = rp.Usage
		e.answers = append([]json.RawMessage(nil), rp.Answers...)
		e.verify = append([]string(nil), rp.Verify...)
		e.requests = 0
		e.verified = 0

		in := review.Input{
			Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
			Intent: review.Intent{
				Slug:     slug,
				Text:     intentText,
				Approval: []byte(intentText),
				Role:     project.Role{Provider: "openai-compatible", Model: "scripted", Effort: "medium"},
			},
			Evidence: review.Evidence{
				Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Model: verify.ModelNone},
			},
			Tools: review.Tools{
				Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Session: s, Enabled: enabled} },
				Record: func(tools.Call, tools.Output) map[string]any { return nil },
				Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
					return sess.Round(ctx, in)
				},
				Home: s.Getenv("HOME"),
			},
			Number: rp.Number,
			Run:    review.Run{ID: "review-account-driver", Dir: runDir},
		}
		if rp.Attempt != nil {
			in.Attempt = *rp.Attempt
		}

		res, rerr := review.Independent{}.Review(s.Context(), in, e)
		verdict, stop := ending(res, rerr)
		var reviewFile map[string]any
		if raw, err := os.ReadFile(filepath.Join(runDir, review.File(rp.Number))); err == nil {
			if err := json.Unmarshal(raw, &reviewFile); err != nil {
				return err
			}
		}
		results = append(results, reviewResult{
			Number:     rp.Number,
			Verdict:    verdict,
			Stop:       stop,
			Requests:   e.requests,
			Account:    res.Account,
			ReviewFile: reviewFile,
		})
	}

	obs := observation{
		Reviews:       results,
		AccountEvents: []map[string]any{},
		ReviewEvents:  []map[string]any{},
	}
	for _, ev := range e.events {
		switch ev["event"] {
		case "review_account":
			obs.AccountEvents = append(obs.AccountEvents, ev)
		case "review":
			obs.ReviewEvents = append(obs.ReviewEvents, ev)
		}
	}
	return json.NewEncoder(os.Stdout).Encode(obs)
}
