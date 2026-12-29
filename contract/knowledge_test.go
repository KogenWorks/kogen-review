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

	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-review/review"
)

const knowledgeHeading = "Knowledge for the Review phase"

func assertKnowledgeInput(t *testing.T, input []any, intent string, knowledge *string, excluded ...string) {
	t.Helper()
	count := 0
	intentPresent := false
	for _, item := range input {
		message, _ := item.(map[string]any)
		text, _ := message["content"].(string)
		if strings.Contains(text, intent) {
			intentPresent = true
		}
		if strings.Contains(text, knowledgeHeading) {
			count++
			if knowledge == nil {
				t.Error("knowledge heading present without review.md")
			} else {
				eq(t, "knowledge user role", message["role"], any("user"))
				eq(t, "knowledge full message", text, knowledgeHeading+"\n\n"+*knowledge)
			}
		}
		for _, other := range excluded {
			if strings.Contains(text, other) {
				t.Errorf("other phase's knowledge reached model: %q", other)
			}
		}
	}
	if !intentPresent {
		t.Error("Intent missing from conversation carrying knowledge")
	}
	want := 0
	if knowledge != nil {
		want = 1
	}
	eq(t, "knowledge message count", count, want)
}

func TestIndependentReviewKnowledgeReachesModelAndCheckpoints(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	knowledge := "Review principle: a breach is sent back.\nSecond line.\n\nLast paragraph, kept whole.\n"
	writeFile(t, filepath.Join(in.Candidate.Root, ".kogen/local/knowledge/review.md"), knowledge)
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "knowledge review verdict", res.Record.Verdict, "approve")
	eq(t, "knowledge requests", len(h.requests), 1)
	assertKnowledgeInput(t, h.requests[0].Input, in.Intent.Text, &knowledge)
	for _, checkpoint := range h.saves {
		session, err := review.DecodeSession(checkpoint.Session)
		if err != nil {
			t.Fatal(err)
		}
		assertKnowledgeInput(t, session.Input, in.Intent.Text, &knowledge)
	}
}

func TestIndependentReviewWithoutKnowledgeCompletes(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "absent knowledge verdict", res.Record.Verdict, "approve")
	eq(t, "absent knowledge requests", len(h.requests), 1)
	assertKnowledgeInput(t, h.requests[0].Input, in.Intent.Text, nil)
}

func TestIndependentReviewKnowledgeExcludesOtherPhases(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	knowledge := "Review knowledge, kept whole.\n"
	shape := "SHAPE-ONLY-MARKER: shape knowledge\n"
	build := "BUILD-ONLY-MARKER: build knowledge\n"
	for name, text := range map[string]string{"review.md": knowledge, "shape.md": shape, "build.md": build} {
		writeFile(t, filepath.Join(in.Candidate.Root, ".kogen/local/knowledge", name), text)
	}
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "phase knowledge verdict", res.Record.Verdict, "approve")
	eq(t, "phase knowledge requests", len(h.requests), 1)
	assertKnowledgeInput(t, h.requests[0].Input, in.Intent.Text, &knowledge, shape, build)
}

func TestIndependentReviewKnowledgeReadErrorStopsBeforeModel(t *testing.T) {
	t.Parallel()
	in, h := newReview(t)
	path := filepath.Join(in.Candidate.Root, ".kogen/local/knowledge/review.md")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := review.Independent{}.Review(context.Background(), in, h)
	var readError *os.PathError
	if !errors.As(err, &readError) || readError.Path != path {
		t.Fatalf("knowledge read error: got %v, want path error for %s", err, path)
	}
	eq(t, "knowledge error requests", len(h.requests), 0)
}

func writeStudioRulesConfig(t *testing.T, root, url string) {
	t.Helper()
	writeFile(t, filepath.Join(root, ".git/info/exclude"), ".kogen/studio-rules.yaml\n")
	writeFile(t, filepath.Join(root, ".kogen/studio-rules.yaml"), "version: 1\nurl: "+url+"\nworkspace_id: optimum\nproduct_id: kogen\nrepo: kogen-review\ntoken_env: CONTRACT_REVIEW_TOKEN\non_unavailable: hold\n")
}

func assertNoStudioRulesCache(t *testing.T, root string) {
	t.Helper()
	cachePath := filepath.Join(root, ".kogen/local/studio-rules")
	if _, err := os.Stat(cachePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("studio-rules cache at %s: got %v, want not exist", cachePath, err)
	}
}

func TestIndependentReviewIgnoresStudioRulesYAML(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "http-403", status: http.StatusForbidden, body: "forbidden"},
		{name: "updated-rule", status: http.StatusOK, body: `{"product":"kogen","repo":"kogen-review","rules":[{"id":"r-live","revision":2,"scope":"repo","topic":"tests","text":"r2-live-studio-update","owner":"team","overrides":null}]}`},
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
			writeStudioRulesConfig(t, root, srv.URL)
			knowledge := "r1\n"
			reviewPath := filepath.Join(root, ".kogen/local/knowledge/review.md")
			writeFile(t, reviewPath, knowledge)
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/shape.md"), "SHAPE_ONLY\n")
			writeFile(t, filepath.Join(root, ".kogen/local/knowledge/build.md"), "BUILD_ONLY\n")

			h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
			res, err := review.Independent{}.Review(context.Background(), in, h)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "verdict", res.Record.Verdict, "approve")
			eq(t, "model requests", len(h.requests), 1)
			eq(t, "loopback HTTP requests", hits.Load(), int32(0))
			assertNoStudioRulesCache(t, root)
			assertKnowledgeInput(t, h.requests[0].Input, in.Intent.Text, &knowledge, "SHAPE_ONLY", "BUILD_ONLY", "r2-live-studio-update", "Studio rules for this review")

			var saved review.Checkpoint
			found := false
			for _, c := range h.saves {
				if c.Stage == route.StageReview {
					saved = c
					found = true
					break
				}
			}
			if !found {
				t.Fatal("review checkpoint: got none, want StageReview checkpoint")
			}

			writeFile(t, reviewPath, "r2-disk-mutated\n")
			in2, h2 := newReview(t)
			in2.Candidate.Root = root
			in2.Checkpoint = &saved
			h2.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
			res2, err := review.Independent{}.Resume(context.Background(), in2, h2)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "resume verdict", res2.Record.Verdict, "approve")
			eq(t, "resume model requests", len(h2.requests), 1)
			eq(t, "loopback HTTP requests after resume", hits.Load(), int32(0))
			assertNoStudioRulesCache(t, root)
			assertKnowledgeInput(t, h2.requests[0].Input, in.Intent.Text, &knowledge, "SHAPE_ONLY", "BUILD_ONLY", "r2-disk-mutated", "r2-live-studio-update", "Studio rules for this review")
		})
	}
}
