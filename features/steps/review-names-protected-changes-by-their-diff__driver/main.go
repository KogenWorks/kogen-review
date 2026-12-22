// The acceptance driver reads one candidate from stdin, makes it in a temporary Git repository and
// prints what review.MaterialOf returns for it as JSON.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// candidate is the reviewed Intent's slug, the files of the start commit and the files the
// candidate writes (path to text), and the protected baseline the review is given.
type candidate struct {
	Slug      string            `json:"slug"`
	Start     map[string]string `json:"start"`
	Changes   map[string]string `json:"changes"`
	Protected []string          `json:"protected"`
}

type output struct {
	Source      string                    `json:"source"`
	PartsSource string                    `json:"parts_source"`
	Files       []map[string]any          `json:"files"`
	Texts       []review.MaterialFileText `json:"texts"`
}

func write(root string, files map[string]string) error {
	for path, text := range files {
		name := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func material(c candidate) (review.MaterialSet, error) {
	none := review.MaterialSet{}
	root, err := os.MkdirTemp("", "protected-changes-")
	if err != nil {
		return none, err
	}
	defer os.RemoveAll(root)
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %v: %w: %s", args, err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := run("init", "-q"); err != nil {
		return none, err
	}
	if err := write(root, c.Start); err != nil {
		return none, err
	}
	if _, err := run("add", "-A"); err != nil {
		return none, err
	}
	if _, err := run("-c", "commit.gpgsign=false", "commit", "-qm", "start"); err != nil {
		return none, err
	}
	start, err := run("rev-parse", "HEAD")
	if err != nil {
		return none, err
	}
	if err := write(root, c.Changes); err != nil {
		return none, err
	}
	if _, err := run("add", "-A"); err != nil {
		return none, err
	}
	tree, err := run("write-tree")
	if err != nil {
		return none, err
	}
	return review.MaterialOf(review.Input{
		Candidate: review.Candidate{Root: root, Repo: git.New(root, nil), Start: start, Tree: tree, Protected: c.Protected},
		Intent:    review.Intent{Slug: c.Slug, Text: "# Sort names\n"},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}},
	})
}

func main() {
	log.SetFlags(0)
	var c candidate
	if err := json.NewDecoder(os.Stdin).Decode(&c); err != nil {
		log.Fatal(err)
	}
	m, err := material(c)
	if err != nil {
		log.Fatal(err)
	}
	texts := append(append([]review.MaterialFileText{}, m.Texts...), m.PartsTexts...)
	if err := json.NewEncoder(os.Stdout).Encode(output{m.Source, m.PartsSource, m.Files, texts}); err != nil {
		log.Fatal(err)
	}
}
