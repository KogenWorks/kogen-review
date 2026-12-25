// Command driver exercises review.Validate and review.MaterialOf over a scratch Git candidate
// whose approved Intent declares design reference a.png.
package main

import (
	"bytes"
	"encoding/json"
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
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const (
	slug      = "fixture"
	reference = "a.png"
	runDir    = ".kogen/local/runs/fixture-run"
	capture   = runDir + "/captures/" + reference
)

type request struct {
	Action        string          `json:"action"` // validate or material
	Accepted      json.RawMessage `json:"accepted_differences"`
	Differences   []string        `json:"differences"`
	KnowledgeMode string          `json:"knowledge_mode"` // absent, text, directory
	KnowledgeText string          `json:"knowledge_text"`
}

type response struct {
	Verdict   string   `json:"verdict"`
	Problems  []string `json:"problems"`
	Error     string   `json:"error"`
	Authority string   `json:"authority"`
}

type noopEnv struct{ review.Env }

func (noopEnv) Unread([]any) ([]string, error) { return nil, nil }

func writeFile(root, rel string, data []byte) error {
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o600)
}

func writePNG(root, rel string, width int) (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, 1))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return "", err
	}
	return core.HashHex(b.Bytes()), writeFile(root, rel, b.Bytes())
}

func runGit(root string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=Fixture",
		"-c", "user.email=fixture@example.test",
		"-c", "commit.gpgsign=false",
	}, args...)...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

func viewImageInput(paths ...string) []any {
	var out []any
	for i, p := range paths {
		args, _ := json.Marshal(map[string]string{"path": p})
		id := fmt.Sprintf("img-%d", i+1)
		out = append(out,
			map[string]any{"type": "function_call", "name": "view_image", "call_id": id, "arguments": string(args)},
			map[string]any{"type": "function_call_output", "call_id": id, "output": []any{map[string]any{"type": "input_image"}}},
		)
	}
	return out
}

func execute(req request) (response, error) {
	root, err := os.MkdirTemp("", "review-diff-decisions-")
	if err != nil {
		return response{}, err
	}
	defer os.RemoveAll(root)

	refSHA, err := writePNG(root, reference, 1)
	if err != nil {
		return response{}, err
	}
	capSHA, err := writePNG(root, capture, 2)
	if err != nil {
		return response{}, err
	}
	entry := map[string]any{
		"file":    reference,
		"sha256":  refSHA,
		"governs": "Primary layout",
		"capture": reference,
	}
	if len(req.Accepted) > 0 {
		entry["accepted_differences"] = req.Accepted
	}
	block, err := json.Marshal([]any{entry})
	if err != nil {
		return response{}, err
	}
	intent := "# Screen fixture\n\n```kogen-design-reference\n" + string(block) + "\n```\n"

	for rel, content := range map[string]string{
		".gitignore":              ".kogen/local/\n",
		"app.txt":                 "start\n",
		project.FeaturePath(slug): "Feature: Fixture\n  Scenario: Render\n    Then it renders\n",
	} {
		if err := writeFile(root, rel, []byte(content)); err != nil {
			return response{}, err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "start"}} {
		if _, err := runGit(root, args...); err != nil {
			return response{}, err
		}
	}
	start, err := runGit(root, "rev-parse", "HEAD")
	if err != nil {
		return response{}, err
	}
	if err := writeFile(root, "app.txt", []byte("candidate\n")); err != nil {
		return response{}, err
	}
	switch req.KnowledgeMode {
	case "text":
		if err := writeFile(root, ".kogen/local/knowledge/review.md", []byte(req.KnowledgeText)); err != nil {
			return response{}, err
		}
	case "directory":
		if err := os.MkdirAll(filepath.Join(root, ".kogen", "local", "knowledge", "review.md"), 0o755); err != nil {
			return response{}, err
		}
	}

	repo := git.New(root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		return response{}, err
	}
	acc := &verify.Acceptance{
		Captures: &verify.AcceptanceCaptures{
			Kept: []verify.KeptCapture{{
				Name:   reference,
				Path:   capture,
				SHA256: capSHA,
				Tree:   tree,
			}},
		},
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    review.Intent{Slug: slug, Text: intent, Role: project.Role{Provider: "chatgpt", Model: "test-model", Effort: "medium"}},
		Evidence:  review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Acceptance: acc}},
		Number:    1,
		Run:       review.Run{ID: "fixture-run", Dir: filepath.Join(root, filepath.FromSlash(runDir))},
	}

	if req.Action == "material" {
		m, err := review.MaterialOf(in)
		if err != nil {
			return response{Error: err.Error()}, nil
		}
		return response{Authority: m.Authority}, nil
	}

	same := "yes"
	diffs := []any{}
	if len(req.Differences) > 0 {
		same = "no"
		for _, d := range req.Differences {
			diffs = append(diffs, d)
		}
	}
	args := map[string]any{
		"verdict":  "approve",
		"findings": []any{},
		"design_references": []any{map[string]any{
			"file":             reference,
			"reference_sha256": refSHA,
			"capture_sha256":   capSHA,
			"capture_tree":     tree,
			"same":             same,
			"differences":      diffs,
		}},
	}
	v, problems, err := review.Validate(in, noopEnv{}, args, viewImageInput(reference, capture))
	if err != nil {
		return response{Error: err.Error()}, nil
	}
	res := response{Problems: problems}
	if v != nil {
		res.Verdict = v.Verdict
	}
	return res, nil
}

func main() {
	var req request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	res, err := execute(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(res); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
