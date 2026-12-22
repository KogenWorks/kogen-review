// Command driver runs one scripted native or external review of a saved candidate whose approved
// Intent declares the design reference a.png, and prints what the reviewer was told and how the
// review ended. The scripted verification keeps a new capture of the tree it measures.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	slug      = "fixture"
	reference = "a.png"
	wrongSHA  = "0000000000000000000000000000000000000000000000000000000000000000"
	wrongTree = "0000000000000000000000000000000000000000"
)

// step is one action of the scripted reviewer. SHA and Tree of an approval name the capture they
// are taken from: old (the first pass's), new (the latest verification's) or wrong.
type step struct {
	Do   string `json:"do"` // edit, open, refresh or approve
	Path string `json:"path"`
	Text string `json:"text"`
	SHA  string `json:"sha"`
	Tree string `json:"tree"`
}

type script struct {
	Mode   string   `json:"mode"` // native or external
	Folder string   `json:"folder"`
	Rounds [][]step `json:"rounds"`
}

type capture struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Tree   string `json:"tree"`
}

// told is what the reviewer received at the start of one round.
type told struct {
	Text          string `json:"text"`
	Verifications int    `json:"verifications"`
	Refusals      int    `json:"refusals"`
}

type result struct {
	ReferenceSHA string         `json:"reference_sha256"`
	Old          capture        `json:"old"`
	New          capture        `json:"new"`
	Opening      string         `json:"opening"`
	Told         []told         `json:"told"`
	Verdict      string         `json:"verdict"`
	ApprovedTree string         `json:"approved_tree"`
	Record       map[string]any `json:"record"`
	Stop         string         `json:"stop"`
}

var errScriptEnded = errors.New("the scripted reviewer has no further round")

type fixture struct {
	review.Env
	script script
	root   string
	start  string
	repo   *git.Repo
	out    result
	passes int
	refuse int
}

func (f *fixture) path(name string) string { return filepath.Join(f.root, filepath.FromSlash(name)) }

func (f *fixture) picture(name string, shade uint8) (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		img.Set(i%2, i/2, color.RGBA{R: shade, G: shade, B: shade, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(f.path(name)), 0o755); err != nil {
		return "", err
	}
	return core.HashHex(b.Bytes()), os.WriteFile(f.path(name), b.Bytes(), 0o600)
}

// pass is a green pass of the current tree that keeps its own capture of a.png.
func (f *fixture) pass() (verify.Pass, capture, error) {
	f.passes++
	tree, err := f.repo.Tree(f.start, nil)
	if err != nil {
		return verify.Pass{}, capture{}, err
	}
	c := capture{Path: fmt.Sprintf(".kogen/local/runs/fixture-run/captures-%d/%s%s", f.passes, f.script.Folder, reference), Tree: tree}
	if c.SHA256, err = f.picture(c.Path, uint8(f.passes*40)); err != nil {
		return verify.Pass{}, capture{}, err
	}
	return verify.Pass{N: f.passes, Clean: true, Green: true, Tree: tree, Acceptance: &verify.Acceptance{
		Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{{Name: reference, Path: c.Path, SHA256: c.SHA256, Tree: c.Tree}}},
	}}, c, nil
}

func (f *fixture) Verify(context.Context) (verify.Pass, error) {
	p, c, err := f.pass()
	f.out.New = c
	return p, err
}

// next records what the reviewer was told and returns its scripted actions of this round.
func (f *fixture) next(text string) ([]step, error) {
	n := len(f.out.Told)
	f.out.Told = append(f.out.Told, told{Text: text, Verifications: f.passes - 1, Refusals: f.refuse})
	if n >= len(f.script.Rounds) {
		return nil, errScriptEnded
	}
	return f.script.Rounds[n], nil
}

func (f *fixture) approval(s step) map[string]any {
	sha := map[string]string{"old": f.out.Old.SHA256, "new": f.out.New.SHA256, "wrong": wrongSHA}[s.SHA]
	tree := map[string]string{"old": f.out.Old.Tree, "new": f.out.New.Tree, "wrong": wrongTree}[s.Tree]
	return map[string]any{"verdict": "approve", "findings": []any{}, "design_references": []any{map[string]any{
		"file": reference, "reference_sha256": f.out.ReferenceSHA, "capture_sha256": sha, "capture_tree": tree,
		"same": "yes", "differences": []any{},
	}}}
}

// Request answers one request of the native reviewer.
func (f *fixture) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	var fresh []string
	for i := len(r.Input) - 1; i >= 0; i-- {
		m, _ := r.Input[i].(map[string]any)
		if m["type"] == "function_call" {
			break
		}
		for _, key := range []string{"content", "output"} {
			if text, ok := m[key].(string); ok {
				fresh = append(fresh, text)
			}
		}
	}
	steps, err := f.next(strings.Join(fresh, "\n"))
	if err != nil {
		return nil, nil, err
	}
	var items []map[string]any
	for i, s := range steps {
		name, args := "submit_review", map[string]any{}
		switch s.Do {
		case "edit":
			name, args = "write_file", map[string]any{"path": s.Path, "content": s.Text}
		case "open":
			name, args = "view_image", map[string]any{"path": map[string]string{"reference": reference, "old": f.out.Old.Path, "new": f.out.New.Path}[s.Path]}
		case "refresh":
			args = map[string]any{"refresh_verification": true}
		case "approve":
			args = f.approval(s)
		}
		b, err := json.Marshal(args)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, map[string]any{"type": "function_call", "name": name, "call_id": fmt.Sprintf("call-%d-%d", len(f.out.Told), i), "arguments": string(b)})
	}
	return &provider.Response{Items: items, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}

func (f *fixture) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	f.out.Opening = m.Authority
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}

func (f *fixture) Write(name string, value any) error {
	if name != review.File(1) {
		return nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	f.out.Record = nil
	return json.Unmarshal(b, &f.out.Record)
}

func (f *fixture) Event(e map[string]any) {
	if e["event"] == "review_allowance" && e["why"] == "rejected_verdict" {
		f.refuse++
	}
}

func (*fixture) Save(review.Checkpoint) error       { return nil }
func (*fixture) Facts(string) error                 { return nil }
func (*fixture) Boundary([]any, *review.Done) error { return nil }
func (*fixture) Unread([]any) ([]string, error)     { return nil, nil }
func (*fixture) Delivered([]any) error              { return nil }
func (*fixture) Custody() error                     { return nil }
func (*fixture) BaselineIntact() error              { return nil }
func (*fixture) Comparison() []string               { return nil }
func (*fixture) Reviewed(core.ReviewRecord) error   { return nil }
func (*fixture) Repaired() error                    { return nil }
func (*fixture) Executor(*core.ExecutorState)       {}
func (*fixture) Progress(string)                    {}
func (*fixture) Err() error                         { return nil }
func (*fixture) Track() error                       { return nil }

// scriptedExecutor is the external reviewer: it edits the checkout itself and submits one
// structured verdict a round.
type scriptedExecutor struct {
	f    *fixture
	desc executor.Descriptor
}

func (x scriptedExecutor) Describe() executor.Descriptor { return x.desc }
func (x scriptedExecutor) Start(_ context.Context, task executor.Task, _ executor.Sink) (executor.Session, error) {
	x.f.out.Opening = task.Brief.Stable
	return x, nil
}
func (x scriptedExecutor) Close() error { return nil }
func (x scriptedExecutor) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: x.desc.Name, Version: x.desc.Version, SessionID: "review-session"}
}

func (x scriptedExecutor) Round(_ context.Context, in executor.Input) (executor.RoundResult, error) {
	steps, err := x.f.next(in.Feedback)
	if err != nil {
		return executor.RoundResult{}, err
	}
	res := executor.RoundResult{Ending: executor.EndFinish, Handle: x.Handle()}
	for _, s := range steps {
		if s.Do == "edit" {
			err = os.WriteFile(x.f.path(s.Path), []byte(s.Text), 0o600)
		} else {
			res.Structured, err = json.Marshal(x.f.approval(s))
		}
		if err != nil {
			return executor.RoundResult{}, err
		}
	}
	return res, nil
}

func (f *fixture) git(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = f.root
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, b)
	}
	return strings.TrimSpace(string(b)), nil
}

func (f *fixture) run() error {
	var err error
	if f.out.ReferenceSHA, err = f.picture(reference, 1); err != nil {
		return err
	}
	block, err := json.Marshal([]map[string]string{{"file": reference, "sha256": f.out.ReferenceSHA, "governs": "Primary screen", "capture": reference}})
	if err != nil {
		return err
	}
	intent := "# Screen fixture\n\n```kogen-design-reference\n" + string(block) + "\n```\n"
	if err := os.MkdirAll(f.path(project.IntentDir(slug)), 0o755); err != nil {
		return err
	}
	for name, text := range map[string]string{
		".gitignore":              ".kogen/local/\n",
		"app.txt":                 "start\n",
		project.FeaturePath(slug): "Feature: Fixture\n  Scenario: Render\n    Then the screen renders\n",
	} {
		if err := os.WriteFile(f.path(name), []byte(text), 0o600); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "start"}} {
		if _, err := f.git(args...); err != nil {
			return err
		}
	}
	if f.start, err = f.git("rev-parse", "HEAD"); err != nil {
		return err
	}
	if err := os.WriteFile(f.path("app.txt"), []byte("candidate\n"), 0o600); err != nil {
		return err
	}
	f.repo = git.New(f.root, nil)
	first, old, err := f.pass()
	if err != nil {
		return err
	}
	f.out.Old = old

	in := review.Input{
		Candidate: review.Candidate{Root: f.root, Repo: f.repo, Start: f.start, Tree: first.Tree},
		Intent: review.Intent{Slug: slug, Text: intent, Approval: []byte(intent), Role: project.Role{
			Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium",
		}},
		Evidence: review.Evidence{Pass: first},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: f.root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, s executor.Session, in executor.Input) (executor.RoundResult, error) {
				return s.Round(ctx, in)
			},
			Home: f.root,
		},
		Number: 1,
		Run:    review.Run{ID: "fixture-run", Dir: f.path(".kogen/local/runs/fixture-run")},
	}
	var res review.Result
	if f.script.Mode == "external" {
		desc := executor.Descriptor{Name: "fixture-executor", Contract: "1", Version: "1.0.0",
			RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {Images: true}}}
		res, err = review.NewExternal(scriptedExecutor{f: f, desc: desc}, desc, 8).Review(context.Background(), in, f)
	} else {
		res, err = review.Independent{}.Review(context.Background(), in, f)
	}
	if err != nil {
		f.out.Stop = err.Error()
	} else {
		f.out.Verdict, f.out.ApprovedTree = res.Record.Verdict, res.Record.Tree
	}
	return json.NewEncoder(os.Stdout).Encode(f.out)
}

func main() {
	f := &fixture{}
	err := json.NewDecoder(os.Stdin).Decode(&f.script)
	if err == nil {
		f.root, err = os.MkdirTemp("", "repaired-screen-")
	}
	if err == nil {
		err = f.run()
		os.RemoveAll(f.root)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
