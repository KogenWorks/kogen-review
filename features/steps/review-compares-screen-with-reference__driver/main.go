// Command designreffixture drives native and external Review for kogen-design-reference scenarios.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type fixture struct {
	HasBlock            bool     `json:"has_block"`
	Mode                string   `json:"mode"`
	ExecutorName        string   `json:"executor_name"`
	ExecutorImages      bool     `json:"executor_images"`
	OpenImages          bool     `json:"open_images"`
	UseRow              bool     `json:"use_row"`
	CaptureHashOverride string   `json:"capture_hash_override"`
	Same                string   `json:"same"`
	Differences         []string `json:"differences"`
}

type observedRow struct {
	File        string   `json:"file"`
	Same        string   `json:"same"`
	Differences []string `json:"differences"`
}

type result struct {
	Tree           string        `json:"tree"`
	Verdict        string        `json:"verdict"`
	ApprovedTree   string        `json:"approved_tree"`
	Stop           string        `json:"stop"`
	Detail         string        `json:"detail"`
	Problems       []string      `json:"problems"`
	ExecutorStarts int           `json:"executor_starts"`
	ComparisonRows []observedRow `json:"comparison_rows"`
}

type rowSchema struct {
	arrayKey string
	refKey   string
	capKey   string
	treeKey  string
	found    bool
}

// discoverRowSchema inspects submit_review's tool definition at run time to find the
// comparison-row array property (identified by items carrying file, same, and differences)
// and its reference-hash, capture-hash, and capture-tree property names.
func discoverRowSchema() rowSchema {
	defs := review.ReviewerToolDefinitions(review.SubmitReviewTool)
	if len(defs) == 0 {
		return rowSchema{}
	}
	params, _ := defs[0]["parameters"].(map[string]any)
	props, _ := params["properties"].(map[string]any)
	for name, raw := range props {
		if name == "verdict" || name == "findings" || name == "cannot_repair" || name == "refresh_verification" {
			continue
		}
		prop, _ := raw.(map[string]any)
		items, _ := prop["items"].(map[string]any)
		itemProps, _ := items["properties"].(map[string]any)
		if itemProps == nil {
			continue
		}
		_, hasFile := itemProps["file"]
		_, hasSame := itemProps["same"]
		_, hasDiff := itemProps["differences"]
		if !hasFile || !hasSame || !hasDiff {
			continue
		}
		rs := rowSchema{arrayKey: name, found: true}
		for k, v := range itemProps {
			if k == "file" || k == "same" || k == "differences" {
				continue
			}
			kl := strings.ToLower(k)
			desc := ""
			if m, ok := v.(map[string]any); ok {
				desc, _ = m["description"].(string)
			}
			dl := strings.ToLower(desc)
			switch {
			case strings.Contains(kl, "tree") || strings.Contains(dl, "tree"):
				rs.treeKey = k
			case strings.Contains(kl, "ref") || strings.Contains(dl, "reference"):
				rs.refKey = k
			case strings.Contains(kl, "cap") || strings.Contains(dl, "capture"):
				rs.capKey = k
			}
		}
		return rs
	}
	return rowSchema{}
}

func collectRows(v any, out *[]observedRow) {
	switch x := v.(type) {
	case map[string]any:
		file, fOK := x["file"].(string)
		same, sOK := x["same"].(string)
		diffRaw, dOK := x["differences"].([]any)
		if fOK && sOK && dOK && file != "" {
			diffs := make([]string, 0, len(diffRaw))
			for _, d := range diffRaw {
				if s, ok := d.(string); ok {
					diffs = append(diffs, s)
				}
			}
			*out = append(*out, observedRow{File: file, Same: same, Differences: diffs})
			return
		}
		for _, child := range x {
			collectRows(child, out)
		}
	case []any:
		for _, child := range x {
			collectRows(child, out)
		}
	}
}

type scriptedEnv struct {
	review.Env
	args        string
	openImages  bool
	refPath     string
	capturePath string
	requests    int
	rows        []observedRow
}

func (s *scriptedEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority + "\n" + m.Source}}, nil
}

func (s *scriptedEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	s.requests++
	if s.requests > 8 {
		return nil, nil, fmt.Errorf("fixture exhausted eight scripted requests")
	}
	if s.openImages && s.requests == 1 {
		a1, _ := json.Marshal(map[string]any{"path": s.refPath})
		a2, _ := json.Marshal(map[string]any{"path": s.capturePath})
		return &provider.Response{Items: []map[string]any{
			{"type": "function_call", "name": "view_image", "call_id": "call-img-1", "arguments": string(a1)},
			{"type": "function_call", "name": "view_image", "call_id": "call-img-2", "arguments": string(a2)},
		}, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
	}
	return &provider.Response{Items: []map[string]any{{
		"type": "function_call", "name": "submit_review", "call_id": fmt.Sprintf("call-%d", s.requests), "arguments": s.args,
	}}, Usage: provider.Usage{Input: 10, Output: 2}}, r.Input, nil
}

func (*scriptedEnv) Save(review.Checkpoint) error       { return nil }
func (*scriptedEnv) Facts(string) error                 { return nil }
func (*scriptedEnv) Boundary([]any, *review.Done) error { return nil }
func (*scriptedEnv) Unread([]any) ([]string, error)     { return nil, nil }
func (*scriptedEnv) Delivered([]any) error              { return nil }
func (*scriptedEnv) Custody() error                     { return nil }
func (*scriptedEnv) BaselineIntact() error              { return nil }
func (*scriptedEnv) Reviewed(core.ReviewRecord) error   { return nil }
func (*scriptedEnv) Executor(*core.ExecutorState)       {}
func (*scriptedEnv) Progress(string)                    {}
func (*scriptedEnv) Event(map[string]any)               {}
func (*scriptedEnv) Err() error                         { return nil }
func (*scriptedEnv) Track() error                       { return nil }
func (*scriptedEnv) Verify(context.Context) (verify.Pass, error) {
	return verify.Pass{}, fmt.Errorf("unexpected verification: this fixture submits no edits")
}

func (s *scriptedEnv) Write(name string, value any) error {
	if name != review.File(1) {
		return nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var parsed any
	if err := json.Unmarshal(b, &parsed); err != nil {
		return err
	}
	s.rows = nil
	collectRows(parsed, &s.rows)
	return nil
}

type fakeExecutor struct {
	desc   executor.Descriptor
	args   string
	starts int
}

func (x *fakeExecutor) Describe() executor.Descriptor { return x.desc }

func (x *fakeExecutor) Start(_ context.Context, _ executor.Task, _ executor.Sink) (executor.Session, error) {
	x.starts++
	return &fakeSession{x: x, id: fmt.Sprintf("ext-session-%d", x.starts)}, nil
}

type fakeSession struct {
	x  *fakeExecutor
	id string
}

func (s *fakeSession) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: s.x.desc.Name, Version: "1.0.0", SessionID: s.id}
}

func (s *fakeSession) Close() error { return nil }

func (s *fakeSession) Round(_ context.Context, _ executor.Input) (executor.RoundResult, error) {
	return executor.RoundResult{
		Ending:     executor.EndFinish,
		Structured: json.RawMessage(s.x.args),
		Handle:     s.Handle(),
	}, nil
}

func writePNG(path string, c color.RGBA) (string, int64, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", 0, err
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for x := 0; x < 2; x++ {
		for y := 0; y < 2; y++ {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return "", 0, err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return "", 0, err
	}
	if err := f.Close(); err != nil {
		return "", 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), int64(len(data)), nil
}

func gitCommand(root string, args ...string) (string, error) {
	argv := append([]string{"-c", "user.name=Review Fixture", "-c", "user.email=review@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, b)
	}
	return strings.TrimSpace(string(b)), nil
}

func drive(f fixture, root string) error {
	const slug = "fixture"
	const scenario = "Render screen"
	refRel := "a.png"
	refSHA, _, err := writePNG(filepath.Join(root, refRel), color.RGBA{R: 1, G: 2, B: 3, A: 255})
	if err != nil {
		return err
	}
	intentText := "# Screen fixture\n\nRender the primary screen.\n"
	if f.HasBlock {
		block, _ := json.Marshal([]map[string]any{{
			"file":    refRel,
			"sha256":  refSHA,
			"governs": "Primary screen layout",
			"capture": refRel,
			"accepted_differences": []map[string]string{{
				"difference": "The primary button sits left of the heading instead of below it.",
			}},
		}})
		intentText += "\n```kogen-design-reference\n" + string(block) + "\n```\n"
	}
	intentDir := filepath.Join(root, project.IntentDir(slug))
	if err := os.MkdirAll(intentDir, 0o755); err != nil {
		return err
	}
	feature := "Feature: Fixture\n  Scenario: " + scenario + "\n    Then the screen renders\n"
	for path, text := range map[string]string{
		filepath.Join(root, ".gitignore"):              ".kogen/local/\n",
		filepath.Join(root, project.FeaturePath(slug)): feature,
		filepath.Join(intentDir, "intent.md"):          intentText,
		filepath.Join(root, "app.txt"):                 "start\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "start"}} {
		if _, err := gitCommand(root, args...); err != nil {
			return err
		}
	}
	start, err := gitCommand(root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("candidate\n"), 0o600); err != nil {
		return err
	}
	repo := git.New(root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		return err
	}
	runDir := filepath.Join(root, ".kogen/local/runs/fixture-run")
	capRel := ".kogen/local/runs/fixture-run/captures/a.png"
	capSHA, capSize, err := writePNG(filepath.Join(root, filepath.FromSlash(capRel)), color.RGBA{R: 4, G: 5, B: 6, A: 255})
	if err != nil {
		return err
	}
	accPayload, _ := json.Marshal(map[string]any{
		"status":    0,
		"scenarios": []map[string]any{{"name": scenario, "status": "passed"}},
		"captures": map[string]any{
			"kept": []map[string]any{{
				"name":   refRel,
				"path":   capRel,
				"sha256": capSHA,
				"size":   capSize,
				"tree":   tree,
			}},
		},
	})
	var acc verify.Acceptance
	if err := json.Unmarshal(accPayload, &acc); err != nil {
		return err
	}

	argsMap := map[string]any{"verdict": "approve", "findings": []any{}}
	if f.UseRow {
		if rs := discoverRowSchema(); rs.found {
			useCapSHA := capSHA
			if f.CaptureHashOverride != "" {
				useCapSHA = f.CaptureHashOverride
			}
			diffs := f.Differences
			if diffs == nil {
				diffs = []string{}
			}
			row := map[string]any{
				"file":        refRel,
				"same":        f.Same,
				"differences": diffs,
			}
			if rs.refKey != "" {
				row[rs.refKey] = refSHA
			}
			if rs.capKey != "" {
				row[rs.capKey] = useCapSHA
			}
			if rs.treeKey != "" {
				row[rs.treeKey] = tree
			}
			argsMap[rs.arrayKey] = []map[string]any{row}
		}
	}
	argsJSON, err := json.Marshal(argsMap)
	if err != nil {
		return err
	}

	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent: review.Intent{Slug: slug, Text: intentText, Approval: []byte(intentText), Role: project.Role{
			Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium",
		}},
		Evidence: review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Acceptance: &acc}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools {
				return &tools.Tools{Root: root, Enabled: enabled}
			},
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: root,
		},
		Number: 1,
		Run:    review.Run{ID: "fixture-run", Dir: runDir},
	}

	env := &scriptedEnv{args: string(argsJSON), openImages: f.OpenImages, refPath: refRel, capturePath: capRel}
	var res review.Result
	var execStarts int
	if f.Mode == "external" {
		desc := executor.Descriptor{
			Name:     f.ExecutorName,
			Contract: "1",
			Version:  "1.0.0",
			RoleCapabilities: map[string]executor.RoleCapabilities{
				executor.RoleReview: {Images: f.ExecutorImages},
			},
		}
		fx := &fakeExecutor{desc: desc, args: string(argsJSON)}
		res, err = review.NewExternal(fx, desc, 4).Review(context.Background(), in, env)
		execStarts = fx.starts
	} else {
		res, err = (review.Independent{}).Review(context.Background(), in, env)
	}

	rows := env.rows
	if rows == nil {
		rows = []observedRow{}
	}
	out := result{
		Tree:           tree,
		Verdict:        res.Record.Verdict,
		Problems:       []string{},
		ExecutorStarts: execStarts,
		ComparisonRows: rows,
	}
	if res.Record.Verdict == "approve" {
		out.ApprovedTree = res.Record.Tree
	}
	if e, ok := sys.AsError(err); ok {
		out.Stop = e.Class + "/" + e.Reason
		out.Detail = e.Detail
	} else if err != nil {
		out.Stop = err.Error()
		out.Detail = err.Error()
	}
	if res.Invalid != nil && len(res.Invalid.Problems) > 0 {
		out.Problems = res.Invalid.Problems
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func main() {
	var f fixture
	if err := json.NewDecoder(os.Stdin).Decode(&f); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	root, err := os.MkdirTemp("", "design-ref-candidate-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(root)
	if err := drive(f, root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
