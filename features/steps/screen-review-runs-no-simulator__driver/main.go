// Command screentask records the task a stand-in reviewer is given for made-up projects.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// made is one made-up project: whether its Intent declares a design reference, and the mode of
// its scripts/screen file (0: no such file).
type made struct {
	name       string
	referenced bool
	mode       os.FileMode
}

var projects = []made{
	{"screen", true, 0o755},
	{"no-script", true, 0},
	{"script-not-executable", true, 0o644},
	{"no-reference-no-script", false, 0},
	{"no-reference", false, 0o755},
}

// captured is what one stand-in reviewer was given: its task and, for an external reviewer, the
// source sent beside it.
type captured struct {
	Task       string `json:"task"`
	SourceHash string `json:"source_hash"`
	InParts    bool   `json:"in_parts"`
}

var errCaptured = errors.New("task captured")

// standInEnv answers the built-in reviewer's caller. Its opening holds the authority only, as
// when the source is pinned in parts, and it stops the review at the first request.
type standInEnv struct {
	review.Env
	task *captured
}

func (standInEnv) Prepare(_ string, m review.MaterialSet, _ project.Role, _ string, _, _ []any) ([]any, error) {
	return []any{map[string]any{"role": "user", "content": m.Authority}}, nil
}

func (s standInEnv) Request(_ context.Context, r review.Request) (*provider.Response, []any, error) {
	texts := []string{r.Instructions}
	for _, item := range r.Input {
		if m, ok := item.(map[string]any); ok {
			if text, ok := m["content"].(string); ok {
				texts = append(texts, text)
			}
		}
	}
	s.task.Task = strings.Join(texts, "\x00")
	return nil, nil, errCaptured
}

func (standInEnv) Save(review.Checkpoint) error       { return nil }
func (standInEnv) Facts(string) error                 { return nil }
func (standInEnv) Boundary([]any, *review.Done) error { return nil }
func (standInEnv) Unread([]any) ([]string, error)     { return nil, nil }
func (standInEnv) Delivered([]any) error              { return nil }
func (standInEnv) Custody() error                     { return nil }
func (standInEnv) BaselineIntact() error              { return nil }
func (standInEnv) Reviewed(core.ReviewRecord) error   { return nil }
func (standInEnv) Executor(*core.ExecutorState)       {}
func (standInEnv) Progress(string)                    {}
func (standInEnv) Event(map[string]any)               {}
func (standInEnv) Write(string, any) error            { return nil }
func (standInEnv) Err() error                         { return nil }
func (standInEnv) Track() error                       { return nil }

// standInExecutor is the external reviewer: it keeps the first brief it is started with.
type standInExecutor struct {
	desc executor.Descriptor
	task *captured
}

func (x standInExecutor) Describe() executor.Descriptor { return x.desc }

func (x standInExecutor) Start(_ context.Context, t executor.Task, _ executor.Sink) (executor.Session, error) {
	sum := sha256.Sum256([]byte(t.Brief.Dynamic))
	*x.task = captured{
		Task:       t.Brief.Stable,
		SourceHash: hex.EncodeToString(sum[:]),
		InParts:    strings.HasPrefix(t.Brief.Dynamic, "# Review part 1 of "),
	}
	return nil, errCaptured
}

func gitCommand(root string, args ...string) (string, error) {
	argv := append([]string{"-c", "user.name=Review Fixture", "-c", "user.email=review@example.test", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.Command("git", argv...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z")
	b, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, b)
	}
	return strings.TrimSpace(string(b)), nil
}

func write(root, rel, text string, mode os.FileMode) error {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// drive reviews the made-up project p once. large adds a file too big for one external prompt.
func drive(p made, route string, large bool, root string) (captured, error) {
	const slug = "fixture"
	var task captured
	picture := "made-up picture"
	sum := sha256.Sum256([]byte(picture))
	pictureHash := hex.EncodeToString(sum[:])
	intentText := "# Screen fixture\n\nRender the primary screen.\n"
	if p.referenced {
		block, err := json.Marshal([]map[string]any{{"file": "a.png", "sha256": pictureHash, "governs": "Primary screen", "capture": "a.png"}})
		if err != nil {
			return task, err
		}
		intentText += "\n```kogen-design-reference\n" + string(block) + "\n```\n"
	}
	// What is committed is the same in every project.
	start := map[string]string{
		".gitignore":              ".kogen/local/\n",
		project.FeaturePath(slug): "Feature: Fixture\n  Scenario: Render screen\n    Then the screen renders\n",
		"a.png":                   picture,
		"app.txt":                 "start\n",
	}
	for rel, text := range start {
		if err := write(root, rel, text, 0o644); err != nil {
			return task, err
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "start"}} {
		if _, err := gitCommand(root, args...); err != nil {
			return task, err
		}
	}
	head, err := gitCommand(root, "rev-parse", "HEAD")
	if err != nil {
		return task, err
	}
	// The script is a file of the checkout that no tree records, so that every project has the
	// same commit and tree.
	if err := write(root, ".git/info/exclude", "scripts/\n", 0o644); err != nil {
		return task, err
	}
	if p.mode != 0 {
		if err := write(root, "scripts/screen", "#!/bin/sh\n", p.mode); err != nil {
			return task, err
		}
	}
	if err := write(root, "app.txt", "candidate\n", 0o644); err != nil {
		return task, err
	}
	if large {
		if err := write(root, "large.txt", strings.Repeat("one line of a large made-up file\n", 20000), 0o644); err != nil {
			return task, err
		}
	}
	repo := git.New(root, nil)
	tree, err := repo.Tree(head, nil)
	if err != nil {
		return task, err
	}
	const captureRel = ".kogen/local/runs/fixture-run/captures/a.png"
	if err := write(root, captureRel, picture, 0o644); err != nil {
		return task, err
	}
	payload, err := json.Marshal(map[string]any{
		"status":    0,
		"scenarios": []map[string]any{{"name": "Render screen", "status": "passed"}},
		"captures": map[string]any{"kept": []map[string]any{{
			"name": "a.png", "path": captureRel, "sha256": pictureHash, "size": len(picture), "tree": tree,
		}}},
	})
	if err != nil {
		return task, err
	}
	var acc verify.Acceptance
	if err := json.Unmarshal(payload, &acc); err != nil {
		return task, err
	}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: head, Tree: tree},
		Intent: review.Intent{Slug: slug, Text: intentText, Approval: []byte(intentText), Role: project.Role{
			Provider: "chatgpt", Model: "fixture-review-model", Effort: "medium",
		}},
		Evidence: review.Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Acceptance: &acc}},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Home:   root,
		},
		Number: 1,
		Run:    review.Run{ID: "fixture-run", Dir: filepath.Join(root, ".kogen/local/runs/fixture-run")},
	}
	env := standInEnv{task: &task}
	if route == "external" {
		desc := executor.Descriptor{
			Name: "stand-in", Contract: "1", Version: "1.0.0",
			RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {Images: true}},
		}
		_, err = review.NewExternal(standInExecutor{desc: desc, task: &task}, desc, 4).Review(context.Background(), in, env)
	} else {
		_, err = (review.Independent{}).Review(context.Background(), in, env)
	}
	if task.Task == "" {
		return task, fmt.Errorf("the %s reviewer of project %s was given no task: %v", route, p.name, err)
	}
	return task, nil
}

// run reviews every made-up project, in groups: one prompt, and for an external reviewer also a
// review in parts.
func run(route string) (map[string]map[string]captured, error) {
	groups := map[string]bool{"one-prompt": false}
	if route == "external" {
		groups["parts"] = true
	}
	out := map[string]map[string]captured{}
	for group, large := range groups {
		out[group] = map[string]captured{}
		for _, p := range projects {
			root, err := os.MkdirTemp("", "screen-task-")
			if err != nil {
				return nil, err
			}
			task, err := drive(p, route, large, root)
			if err := errors.Join(err, os.RemoveAll(root)); err != nil {
				return nil, err
			}
			out[group][p.name] = task
		}
	}
	return out, nil
}

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "native" && os.Args[1] != "external") {
		fmt.Fprintln(os.Stderr, "usage: screentask native|external")
		os.Exit(2)
	}
	out, err := run(os.Args[1])
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
