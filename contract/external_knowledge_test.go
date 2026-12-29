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

func TestExternalReviewKnowledge(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"whole", "multipart"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
			const knowledge = "Brand: use the approved logo.\n\nPreserve spacing.\n"
			path := filepath.Join(root, ".kogen/local/knowledge/review.md")
			writeFile(t, path, knowledge)
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/shape.md"), "SHAPE_ONLY")
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/build.md"), "BUILD_ONLY")
			note := structured(`{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"note","message":"n"}]}`)
			x := &fakeExecutor{t: t, results: []executor.RoundResult{note, note, note, note}}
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
			eq(t, "multipart", len(x.tasks) > 1, name == "multipart")
			eq(t, "executor inputs", len(x.inputs), len(x.tasks))
			authority, err := os.ReadFile(filepath.Join(in.Run.Dir, "executor-review/review-1-authority.txt"))
			if err != nil {
				t.Fatal(err)
			}
			for _, task := range x.tasks {
				eq(t, "recorded stable brief", task.Brief.Stable, string(authority))
				text := task.Brief.Stable + task.Brief.Dynamic
				eq(t, "delivery of review knowledge", strings.Count(text, knowledgeHeading+"\n\n"+knowledge), 1)
				for _, other := range []string{"SHAPE_ONLY", "BUILD_ONLY", "MUTATED_AFTER_START"} {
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
	t.Parallel()
	for _, name := range []string{"unreadable", "oversized"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in, h := newReview(t)
			path := filepath.Join(in.Candidate.Root, ".kogen/local/knowledge/review.md")
			switch name {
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
			case "unreadable":
				var e *os.PathError
				if !errors.As(err, &e) || e.Path != path {
					t.Fatalf("unreadable knowledge error: got %v, want path error for %s", err, path)
				}
			case "oversized":
				wantError(t, name, err, "candidate", "context_budget_exceeded")
			}
		})
	}
}

func TestExternalReviewIgnoresStudioRulesYAML(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		multipart bool
		status    int
		body      string
	}{
		{name: "whole-http-403", multipart: false, status: http.StatusForbidden, body: "forbidden"},
		{name: "multipart-http-403", multipart: true, status: http.StatusForbidden, body: "forbidden"},
		{name: "whole-updated-rule", multipart: false, status: http.StatusOK, body: `{"product":"kogen","repo":"kogen-review","rules":[{"id":"r-live","revision":2,"scope":"repo","topic":"tests","text":"r2-live-studio-update","owner":"team","overrides":null}]}`},
		{name: "multipart-updated-rule", multipart: true, status: http.StatusOK, body: `{"product":"kogen","repo":"kogen-review","rules":[{"id":"r-live","revision":2,"scope":"repo","topic":"tests","text":"r2-live-studio-update","owner":"team","overrides":null}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hits := new(atomic.Int32)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			t.Cleanup(srv.Close)

			in, h := newReview(t)
			root := in.Candidate.Root
			if tc.multipart {
				writeFile(t, filepath.Join(root, "app.txt"), strings.Repeat("candidate line\n", tools.InputBudgetBytes/14))
				tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
				if err != nil {
					t.Fatal(err)
				}
				in.Candidate.Tree, in.Evidence.Pass.Tree = tree, tree
			}
			writeStudioRulesConfig(t, root, srv.URL)
			const knowledge = "r1\n"
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/review.md"), knowledge)
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/shape.md"), "SHAPE_ONLY\n")
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/build.md"), "BUILD_ONLY\n")

			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(approve), structured(approve), structured(approve), structured(approve)}}
			res, err := review.NewExternal(x, externalDescriptor(), 4).Review(context.Background(), in, h)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "verdict", res.Record.Verdict, "approve")
			eq(t, "loopback HTTP requests", hits.Load(), int32(0))
			assertNoStudioRulesCache(t, root)
			eq(t, "multipart", len(x.tasks) > 1, tc.multipart)
			for _, task := range x.tasks {
				text := task.Brief.Stable + task.Brief.Dynamic
				eq(t, "review knowledge delivery", strings.Count(text, knowledgeHeading+"\n\n"+knowledge), 1)
				for _, other := range []string{"SHAPE_ONLY", "BUILD_ONLY", "r2-live-studio-update", "Studio rules for this review"} {
					if strings.Contains(text, other) {
						t.Errorf("unexpected %s in external brief", other)
					}
				}
			}
		})
	}
}
