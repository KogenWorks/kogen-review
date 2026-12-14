package contract

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
)

func studioForReview(t *testing.T, root string, status int) *atomic.Int32 {
	t.Helper()
	t.Setenv("CONTRACT_REVIEW_TOKEN", "review-fixture-secret")
	hits := new(atomic.Int32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer review-fixture-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, `{"product":"kogen","repo":"kogen-review","rules":[{"id":"r-1","revision":2,"scope":"repo","topic":"tests","text":"Every finding cites evidence.","owner":"team","overrides":null}]}`)
	}))
	t.Cleanup(srv.Close)
	writeFile(t, filepath.Join(root, ".git/info/exclude"), ".kogen/studio-rules.yaml\n")
	writeFile(t, filepath.Join(root, ".kogen/studio-rules.yaml"), "version: 1\nurl: "+srv.URL+"\nworkspace_id: optimum\nproduct_id: kogen\nrepo: kogen-review\ntoken_env: CONTRACT_REVIEW_TOKEN\non_unavailable: hold\n")
	return hits
}

func TestExternalReviewKnowledge(t *testing.T) {
	for _, name := range []string{"whole", "multipart"} {
		t.Run(name, func(t *testing.T) {
			in, h := newReview(t)
			root := in.Candidate.Root
			if name == "multipart" {
				if err := os.MkdirAll(filepath.Join(in.Run.Dir, "knowledge"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join("runs", in.Run.ID, "knowledge"), filepath.Join(root, ".kogen/local/knowledge")); err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(root, "app.txt"), strings.Repeat("candidate line\n", tools.InputBudgetBytes/14))
				tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
				if err != nil {
					t.Fatal(err)
				}
				in.Candidate.Tree, in.Evidence.Pass.Tree = tree, tree
			}
			hits := studioForReview(t, root, http.StatusOK)
			const knowledge = "Brand: use the approved logo.\n\nPreserve spacing.\n"
			path := filepath.Join(root, ".kogen/local/knowledge/review.md")
			writeFile(t, path, knowledge)
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/shape.md"), "SHAPE_ONLY")
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/build.md"), "BUILD_ONLY")
			note := func(rule string) executor.RoundResult {
				return structured(`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"n","rule":"` + rule + `"}]}`)
			}
			x := &fakeExecutor{t: t, results: []executor.RoundResult{note("r-1@1"), note("r-1@2"), note("r-1@2"), note("r-1@2"), note("r-1@2")}}
			in.Tools.Round = func(ctx context.Context, s executor.Session, input executor.Input) (executor.RoundResult, error) {
				if len(x.inputs) == 0 {
					writeFile(t, path, "MUTATED_AFTER_START")
				}
				return s.Round(ctx, input)
			}
			res, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "verdict", res.Record.Verdict, "approve")
			eq(t, "Studio reads", hits.Load(), int32(1))
			eq(t, "multipart", len(x.tasks) > 1, name == "multipart")
			eq(t, "one refused rule", len(x.inputs), len(x.tasks)+1)
			if len(x.inputs) < 2 || !strings.Contains(x.inputs[1].Feedback, "finding rule r-1@1 is not an applied Studio rule") {
				t.Fatalf("missing rule correction: %v", x.inputs)
			}
			authority, err := os.ReadFile(filepath.Join(in.Run.Dir, "executor-review/review-1-authority.txt"))
			if err != nil {
				t.Fatal(err)
			}
			for _, task := range x.tasks {
				eq(t, "recorded stable brief", task.Brief.Stable, string(authority))
				text := task.Brief.Stable + task.Brief.Dynamic
				for _, want := range []string{knowledgeHeading + "\n\n" + knowledge, "Studio rules for this review", "origin: live\ncontent_hash: sha256:", "r-1@2 topic=tests scope=repo owner=team: Every finding cites evidence."} {
					eq(t, "delivery of "+want, strings.Count(text, want), 1)
				}
				for _, other := range []string{"review-fixture-secret", "SHAPE_ONLY", "BUILD_ONLY", "MUTATED_AFTER_START"} {
					if strings.Contains(text, other) {
						t.Errorf("unexpected %s", other)
					}
				}
				if len(text) > tools.InputBudgetBytes {
					t.Errorf("oversized prompt %d", len(text))
				}
			}
		})
	}
}

func TestExternalReviewKnowledgeStopsBeforeStart(t *testing.T) {
	for _, name := range []string{"refused", "unreadable", "oversized"} {
		t.Run(name, func(t *testing.T) {
			in, h := newReview(t)
			path := filepath.Join(in.Candidate.Root, ".kogen/local/knowledge/review.md")
			switch name {
			case "refused":
				studioForReview(t, in.Candidate.Root, http.StatusForbidden)
			case "unreadable":
				if err := os.MkdirAll(path, 0755); err != nil {
					t.Fatal(err)
				}
			case "oversized":
				writeFile(t, path, strings.Repeat("x", tools.InputBudgetBytes))
			}
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(approve)}}
			_, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
			eq(t, "executor starts", x.starts, 0)
			switch name {
			case "refused":
				if err == nil || err.Error() != "rules/refused: http_403" {
					t.Fatal(err)
				}
			case "unreadable":
				var e *os.PathError
				if !errors.As(err, &e) || e.Path != path {
					t.Fatal(err)
				}
			case "oversized":
				wantError(t, name, err, "candidate", "context_budget_exceeded")
			}
		})
	}
}
