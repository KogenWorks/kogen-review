// Command driver runs one scripted native or external review of a saved candidate whose approved
// Intent declares the design reference a.png. The scripted reviewer approves once with one
// comparison row; the driver prints what the reviewer was told and how the review ended.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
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
	runDir    = ".kogen/local/runs/fixture-run"
	capture   = runDir + "/captures/" + reference
)

type script struct {
	Mode string `json:"mode"` // native or external
	// Accepted is the entry's accepted_differences as the Intent holds it; the entry has no such
	// field when it is absent.
	Accepted    json.RawMessage `json:"accepted_differences"`
	Differences []string        `json:"differences"`
}

type result struct {
	Opening  string         `json:"opening"`
	Refusal  string         `json:"refusal"` // what the reviewer was told after its approval
	Verdict  string         `json:"verdict"`
	Record   map[string]any `json:"record"`
	Progress []string       `json:"progress"`
	Stop     string         `json:"stop"`
}

var errScriptEnded = errors.New("the scripted reviewer has no further round")

type fixture struct {
	review.Env
	script   script
	root     string
	approval string
	asked    int
	out      result
}

func (f *fixture) write(name string, data []byte) error {
	path := filepath.Join(f.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// picture writes an opaque PNG of the given width and returns its SHA-256.
func (f *fixture) picture(name string, width int) (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, 1))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "", err
	}
	return core.HashHex(b.Bytes()), f.write(name, b.Bytes())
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

// Request answers the native reviewer: it opens both pictures, then approves.
func (f *fixture) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	f.asked++
	call := func(id, name, args string) map[string]any {
		return map[string]any{"type": "function_call", "call_id": id, "name": name, "arguments": args}
	}
	var items []map[string]any
	switch f.asked {
	case 1:
		items = append(items, call("open-reference", "view_image", `{"path":"`+reference+`"}`), call("open-capture", "view_image", `{"path":"`+capture+`"}`))
	case 2:
		items = append(items, call("approve", "submit_review", f.approval))
	default:
		for _, item := range r.Input {
			if m, _ := item.(map[string]any); m["type"] == "function_call_output" && m["call_id"] == "approve" {
				f.out.Refusal, _ = m["output"].(string)
			}
		}
		return nil, nil, errScriptEnded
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

func (f *fixture) Progress(line string) { f.out.Progress = append(f.out.Progress, line) }

func (*fixture) Event(map[string]any)               {}
func (*fixture) Save(review.Checkpoint) error       { return nil }
func (*fixture) Facts(string) error                 { return nil }
func (*fixture) Boundary([]any, *review.Done) error { return nil }
func (*fixture) Unread([]any) ([]string, error)     { return nil, nil }
func (*fixture) Delivered([]any) error              { return nil }
func (*fixture) Custody() error                     { return nil }
func (*fixture) BaselineIntact() error              { return nil }
func (*fixture) Reviewed(core.ReviewRecord) error   { return nil }
func (*fixture) Executor(*core.ExecutorState)       {}
func (*fixture) Err() error                         { return nil }
func (*fixture) Track() error                       { return nil }

// scriptedExecutor is the external reviewer: it approves in its first round.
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
	x.f.asked++
	if x.f.asked > 1 {
		x.f.out.Refusal = in.Feedback
		return executor.RoundResult{}, errScriptEnded
	}
	return executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage(x.f.approval), Handle: x.Handle()}, nil
}

func (f *fixture) run() error {
	referenceSHA, err := f.picture(reference, 1)
	if err != nil {
		return err
	}
	captureSHA, err := f.picture(capture, 2)
	if err != nil {
		return err
	}
	entry := map[string]any{"file": reference, "sha256": referenceSHA, "governs": "Primary screen", "capture": reference}
	if f.script.Accepted != nil {
		entry["accepted_differences"] = f.script.Accepted
	}
	block, err := json.Marshal([]any{entry})
	if err != nil {
		return err
	}
	intent := "# Screen fixture\n\n```kogen-design-reference\n" + string(block) + "\n```\n"
	for name, text := range map[string]string{
		".gitignore":              ".kogen/local/\n",
		"app.txt":                 "start\n",
		project.FeaturePath(slug): "Feature: Fixture\n  Scenario: Render\n    Then the screen renders\n",
	} {
		if err := f.write(name, []byte(text)); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "start"}} {
		if _, err := f.git(args...); err != nil {
			return err
		}
	}
	start, err := f.git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if err := f.write("app.txt", []byte("candidate\n")); err != nil {
		return err
	}
	repo := git.New(f.root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		return err
	}
	approval, err := json.Marshal(map[string]any{"verdict": "approve", "findings": []any{}, "design_references": []any{map[string]any{
		"file": reference, "reference_sha256": referenceSHA, "capture_sha256": captureSHA, "capture_tree": tree,
		"same": "no", "differences": f.script.Differences,
	}}})
	if err != nil {
		return err
	}
	f.approval = string(approval)

	in := review.Input{
		Candidate: review.Candidate{Root: f.root, Repo: repo, Start: start, Tree: tree},
		Intent: review.Intent{Slug: slug, Text: intent, Approval: []byte(intent), Role: project.Role{
			Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium",
		}},
		Evidence: review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Acceptance: &verify.Acceptance{
			Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{{Name: reference, Path: capture, SHA256: captureSHA, Tree: tree}}},
		}}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: f.root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, s executor.Session, in executor.Input) (executor.RoundResult, error) {
				return s.Round(ctx, in)
			},
			Home: f.root,
		},
		Number: 1,
		Run:    review.Run{ID: "fixture-run", Dir: filepath.Join(f.root, filepath.FromSlash(runDir))},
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
		f.out.Verdict = res.Record.Verdict
	}
	return json.NewEncoder(os.Stdout).Encode(f.out)
}

func main() {
	f := &fixture{}
	err := json.NewDecoder(os.Stdin).Decode(&f.script)
	if err == nil {
		f.root, err = os.MkdirTemp("", "picture-differences-")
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
