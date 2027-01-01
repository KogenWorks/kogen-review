package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

type output struct {
	DefaultSource      string           `json:"default_source"`
	FullContextSource  string           `json:"full_context_source"`
	DefaultFiles       []map[string]any `json:"default_files"`
	DefaultSourceBytes int              `json:"default_source_bytes"`
	FullSourceBytes    int              `json:"full_source_bytes"`
}

func runGit(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Acceptance",
		"GIT_AUTHOR_EMAIL=acceptance@example.invalid",
		"GIT_COMMITTER_NAME=Acceptance",
		"GIT_COMMITTER_EMAIL=acceptance@example.invalid",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

func writeFile(root, rel, content string) {
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		panic(err)
	}
}

func main() {
	root, err := os.MkdirTemp("", "kogen-review-diff-first-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(root)

	runGit(root, "init", "-q", "-b", "main")
	writeFile(root, ".kogen/intents/diff-first/acceptance.feature", "Feature: diff-first\n")
	writeFile(root, "modified_a.go", "package sample\n\nfunc Alpha() string {\n\treturn \"old-alpha\"\n}\n")
	writeFile(root, "modified_b.go", "package sample\n\nfunc Beta() string {\n\treturn \"old-beta\"\n}\n")
	writeFile(root, "deleted.go", "package sample\n\nfunc Removed() string {\n\treturn \"deleted-sentinel\"\n}\n")
	runGit(root, "add", "-A")
	runGit(root, "commit", "-qm", "start")
	start := runGit(root, "rev-parse", "HEAD")

	writeFile(root, "modified_a.go", "package sample\n\nfunc Alpha() string {\n\treturn \"new-alpha\"\n}\n")
	writeFile(root, "modified_b.go", "package sample\n\nfunc Beta() string {\n\treturn \"new-beta\"\n}\n")
	if err := os.Remove(filepath.Join(root, "deleted.go")); err != nil {
		panic(err)
	}
	addedOne := "package sample\n\n" + strings.Repeat("const AddedOneLine = \"ADDED_ONE_BODY_SENTINEL\"\n", 40)
	addedTwo := "package sample\n\n" + strings.Repeat("const AddedTwoLine = \"ADDED_TWO_BODY_SENTINEL\"\n", 40)
	writeFile(root, "added_one.go", addedOne)
	writeFile(root, "added_two.go", addedTwo)
	runGit(root, "add", "-A")
	runGit(root, "commit", "-qm", "candidate")
	tree := runGit(root, "rev-parse", "HEAD^{tree}")

	repo := gitpkg.New(root, nil)
	base := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    review.Intent{Slug: "diff-first", Text: "# Diff First\n"},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}},
	}
	defMat, err := review.MaterialOf(base)
	if err != nil {
		panic(err)
	}
	fullIn := base
	fullIn.FullContext = true
	fullMat, err := review.MaterialOf(fullIn)
	if err != nil {
		panic(err)
	}

	enc := output{
		DefaultSource:      defMat.Source,
		FullContextSource:  fullMat.Source,
		DefaultFiles:       defMat.Files,
		DefaultSourceBytes: len(defMat.Source),
		FullSourceBytes:    len(fullMat.Source),
	}
	if err := json.NewEncoder(os.Stdout).Encode(enc); err != nil {
		panic(err)
	}
}
