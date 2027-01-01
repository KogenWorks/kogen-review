//go:build spec

package spec_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/durable"
	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

var specBinaryPath string

func TestMain(m *testing.M) {
	specBinaryPath = os.Getenv("KOGEN_REVIEW_SPEC_BIN")
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || strings.HasPrefix(k, "KOGEN_") ||
			strings.HasPrefix(k, "OPENAI_") || strings.HasPrefix(k, "ANTHROPIC_") ||
			strings.HasPrefix(k, "GEMINI_") || strings.HasPrefix(k, "CLAUDE_") ||
			strings.HasPrefix(k, "STUDIO_") ||
			k == "EMAIL" || k == "HTTP_PROXY" || k == "HTTPS_PROXY" || k == "ALL_PROXY" ||
			k == "http_proxy" || k == "https_proxy" || k == "all_proxy" {
			os.Unsetenv(k)
		}
	}
	home, err := os.MkdirTemp("", "kogen-review-spec-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("KOGEN_PROVIDER_URL", "http://127.0.0.1:9")
	os.Setenv("KOGEN_AUTH_URL", "http://127.0.0.1:9")
	os.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	durable.SkipSyncInTests()
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func isolatedGitEnv(extra ...string) []string {
	overrides := map[string]bool{}
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			overrides[k] = true
		}
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GIT_") || overrides[k] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, append([]string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, extra...)...)
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = isolatedGitEnv(
		"GIT_AUTHOR_NAME=Spec Test",
		"GIT_AUTHOR_EMAIL=spec@example.invalid",
		"GIT_COMMITTER_NAME=Spec Test",
		"GIT_COMMITTER_EMAIL=spec@example.invalid",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFileMode(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	writeFileMode(t, path, []byte(text), 0o644)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decodeMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode JSON: %v (%s)", err, raw)
	}
	return m
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type specEnv struct {
	t           *testing.T
	dir         string
	mu          sync.Mutex
	answers     []*provider.Response
	reqErrs     []error
	requests    []review.Request
	verifyAtReq []int
	verifies    []verify.Pass
	verifyCall  int
	unread      []string
	events      []map[string]any
	progress    []string
	saves       []review.Checkpoint
	last        *core.ReviewRecord
	executor    *core.ExecutorState
}

func (e *specEnv) Prepare(tree string, m review.MaterialSet, role project.Role, instructions string, defs, diagnostic []any) ([]any, error) {
	items := []any{map[string]any{"role": "user", "content": m.Authority}}
	items = append(items, diagnostic...)
	return append(items, map[string]any{"role": "user", "content": m.Source}), nil
}

func (e *specEnv) Unread([]any) ([]string, error) { return e.unread, nil }
func (e *specEnv) Delivered([]any) error          { return nil }
func (e *specEnv) Custody() error                 { return nil }
func (e *specEnv) Prefill(_ project.Role, _ string, _, input []any) ([]any, error) {
	return input, nil
}

func (e *specEnv) Request(ctx context.Context, r review.Request) (*provider.Response, []any, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests = append(e.requests, r)
	e.verifyAtReq = append(e.verifyAtReq, e.verifyCall)
	if len(e.reqErrs) > 0 {
		err := e.reqErrs[0]
		e.reqErrs = e.reqErrs[1:]
		if err != nil {
			return nil, r.Input, err
		}
	}
	if len(e.answers) == 0 {
		e.t.Fatalf("no scripted answer left after %d requests", len(e.requests))
	}
	resp := e.answers[0]
	e.answers = e.answers[1:]
	return resp, r.Input, nil
}

func (e *specEnv) Verify(context.Context) (verify.Pass, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.verifyCall++
	if len(e.verifies) == 0 {
		e.t.Fatal("unexpected Env.Verify call")
	}
	p := e.verifies[0]
	e.verifies = e.verifies[1:]
	return p, nil
}

func (e *specEnv) Feedback(pass verify.Pass, completion string) string {
	return "feedback pass " + strconv.Itoa(pass.N) + "; call " + completion
}

func (e *specEnv) BaselineIntact() error              { return nil }
func (e *specEnv) Comparison() []string               { return nil }
func (e *specEnv) Boundary([]any, *review.Done) error { return nil }
func (e *specEnv) Reviewed(r core.ReviewRecord) error { e.last = &r; return nil }
func (e *specEnv) Repaired() error                    { return nil }
func (e *specEnv) Executor(x *core.ExecutorState)     { e.executor = x }
func (e *specEnv) Track() error                       { return nil }
func (e *specEnv) Facts(string) error                 { return nil }
func (e *specEnv) Progress(line string)               { e.progress = append(e.progress, line) }
func (e *specEnv) Event(ev map[string]any)            { e.events = append(e.events, ev) }
func (e *specEnv) Err() error                         { return nil }
func (e *specEnv) Save(c review.Checkpoint) error     { e.saves = append(e.saves, c); return nil }
func (e *specEnv) Write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(e.dir, name), b, 0o600)
}

var _ review.Env = (*specEnv)(nil)

func submitCall(args string) *provider.Response {
	return &provider.Response{
		Items: []map[string]any{{
			"type": "function_call", "call_id": "call-submit", "name": "submit_review", "arguments": args,
		}},
		Usage: provider.Usage{Input: 10, Output: 5},
	}
}

func toolCall(id, name, args string) *provider.Response {
	return &provider.Response{
		Items: []map[string]any{{
			"type": "function_call", "call_id": id, "name": name, "arguments": args,
		}},
		Usage: provider.Usage{Input: 10, Output: 5},
	}
}

func proseResponse(text string) *provider.Response {
	return &provider.Response{
		Items: []map[string]any{{
			"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text}},
		}},
		Usage: provider.Usage{Input: 10, Output: 5},
	}
}

type specExecutor struct {
	t           *testing.T
	results     []executor.RoundResult
	tasks       []executor.Task
	starts      int
	sessionIDs  []string
	promptLimit int
}

func (x *specExecutor) Describe() executor.Descriptor {
	return executor.Descriptor{
		Name:             "spec-executor",
		Contract:         "1",
		Version:          "1.0.0",
		RoleCapabilities: map[string]executor.RoleCapabilities{executor.RoleReview: {Images: true}},
	}
}

func (x *specExecutor) FirstPromptLimit(string) int {
	return x.promptLimit
}

func (x *specExecutor) Start(ctx context.Context, task executor.Task, emit executor.Sink) (executor.Session, error) {
	x.starts++
	x.tasks = append(x.tasks, task)
	id := fmt.Sprintf("ext-session-%d", x.starts)
	if len(x.sessionIDs) >= x.starts && x.sessionIDs[x.starts-1] != "" {
		id = x.sessionIDs[x.starts-1]
	}
	return &specSession{x: x, id: id}, nil
}

type specSession struct {
	x  *specExecutor
	id string
}

func (s *specSession) Handle() executor.Handle {
	return executor.Handle{Role: executor.RoleReview, Executor: "spec-executor", Version: "1.0.0", SessionID: s.id}
}

func (s *specSession) Close() error { return nil }

func (s *specSession) Round(ctx context.Context, in executor.Input) (executor.RoundResult, error) {
	if len(s.x.results) == 0 {
		s.x.t.Fatalf("no scripted external round left after %d starts", s.x.starts)
	}
	r := s.x.results[0]
	s.x.results = s.x.results[1:]
	r.Handle = s.Handle()
	return r, nil
}

func makeRepoInput(t *testing.T, slug, intentText, featureText string, startFiles map[string]string, candidateEdits map[string][]byte, deletions []string) (review.Input, *specEnv) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, root, "init", "-q", "-b", "main")
	writeText(t, filepath.Join(root, ".gitignore"), ".kogen/local/\n")
	for rel, content := range startFiles {
		writeText(t, filepath.Join(root, rel), content)
	}
	writeText(t, filepath.Join(root, project.IntentMDPath(slug)), intentText)
	if featureText != "" {
		writeText(t, filepath.Join(root, project.FeaturePath(slug)), featureText)
	}
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "start")
	start := runGit(t, root, "rev-parse", "HEAD")

	for rel, data := range candidateEdits {
		writeFileMode(t, filepath.Join(root, rel), data, 0o644)
	}
	for _, rel := range deletions {
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			t.Fatal(err)
		}
	}
	repo := gitpkg.New(root, isolatedGitEnv())
	tree, err := repo.Tree(start, nil)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(root, ".kogen/local/runs/spec-run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	env := &specEnv{t: t, dir: runDir}
	in := review.Input{
		Candidate: review.Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent: review.Intent{
			Slug: slug,
			Text: intentText,
			Role: project.Role{Provider: "chatgpt", Model: "spec-model", Effort: "medium"},
		},
		Evidence: review.Evidence{
			Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree},
		},
		Tools: review.Tools{
			Native: func(enabled []string) *tools.Tools { return &tools.Tools{Root: root, Enabled: enabled} },
			Record: func(tools.Call, tools.Output) map[string]any { return nil },
			Round: func(ctx context.Context, sess executor.Session, in executor.Input) (executor.RoundResult, error) {
				return sess.Round(ctx, in)
			},
			Home: os.Getenv("HOME"),
		},
		Number: 1,
		Run:    review.Run{ID: "spec-run", Dir: runDir},
	}
	return in, env
}

func refreshTree(t *testing.T, in *review.Input) string {
	t.Helper()
	tree, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
	if err != nil {
		t.Fatal(err)
	}
	in.Candidate.Tree = tree
	in.Evidence.Pass.Tree = tree
	return tree
}

type reviewWorld struct {
	in             review.Input
	env            *specEnv
	mat            review.MaterialSet
	matAlt         review.MaterialSet
	matErr         error
	outsideLink    string
	checks         map[string]any
	res1           review.Result
	err1           error
	res2           review.Result
	err2           error
	env2           *specEnv
	in2            review.Input
	bin            string
	srv            *httptest.Server
	srvHits        atomic.Int64
	srvScript      []http.HandlerFunc
	srvMu          sync.Mutex
	sessionEncoded json.RawMessage
	decodeCleanErr error
	decodeTrailErr error
}

func newLoopbackChatGPT(t *testing.T, w *reviewWorld) {
	t.Helper()
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		_, _ = io.ReadAll(req.Body)
		w.srvHits.Add(1)
		w.srvMu.Lock()
		var h http.HandlerFunc
		if len(w.srvScript) > 0 {
			h = w.srvScript[0]
			w.srvScript = w.srvScript[1:]
		}
		w.srvMu.Unlock()
		if h == nil {
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(rw, `{"error":{"code":"empty_script","type":"invalid_request_error","message":"no handler"}}`)
			return
		}
		h(rw, req)
	}))
	t.Cleanup(w.srv.Close)
}

func sseHandler(items ...map[string]any) http.HandlerFunc {
	return func(rw http.ResponseWriter, req *http.Request) {
		rw.Header().Set("Content-Type", "text/event-stream")
		for i, item := range items {
			b, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "output_index": i, "item": item})
			_, _ = fmt.Fprintf(rw, "data: %s\n\n", b)
		}
		done, _ := json.Marshal(map[string]any{
			"type": "response.completed",
			"response": map[string]any{
				"usage": map[string]any{
					"input_tokens":         10,
					"input_tokens_details": map[string]any{"cached_tokens": 0},
					"output_tokens":        5,
				},
			},
		})
		_, _ = fmt.Fprintf(rw, "data: %s\n\n", done)
	}
}

func runCLI(t *testing.T, bin string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = isolatedGitEnv(extraEnv...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec %s: %v", bin, err)
		}
	}
	return code, out.String(), errBuf.String()
}

func makeBindings() []stepBinding {
	return append(promiseBindings(), []stepBinding{
		{
			re: regexp.MustCompile(`^a review repository with start files "([^"]+)", "([^"]+)" and "([^"]+)" and README "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				readme := strings.ReplaceAll(m[4], `\n`, "\n")
				intent := "# Ordinary\n\nSlug: ord\nModel: not applicable — ordinary\nAcceptance:\n- .kogen/intents/ord/acceptance.feature\n"
				w.in, w.env = makeRepoInput(t, "ord", intent, "Feature: Ord\n  Scenario: Ok\n    Then ok\n", map[string]string{
					m[1]:        "before\n",
					m[2]:        "gone\n",
					m[3]:        "check one\ncheck two\n",
					"README.md": readme,

					"spec/quint/custody.qnt":       "module custody_living {}\n",
					"spec/features/review.feature": "Feature: living review\n",
					".kogen/intents/ord/model.qnt": "module committed_intent_model {}\n",
					".kogen/models/ord/model.qnt":  "module committed_cached_model {}\n",
				}, nil, nil)
			},
		},
		{
			re: regexp.MustCompile(`^the candidate edits "([^"]+)", deletes "([^"]+)", adds UTF-8 "([^"]+)", adds binary "([^"]+)", and edits allowed protected "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				root := w.in.Candidate.Root
				writeText(t, filepath.Join(root, m[1]), "after\n")
				if err := os.Remove(filepath.Join(root, m[2])); err != nil {
					t.Fatal(err)
				}
				writeText(t, filepath.Join(root, m[3]), "hello added\n")
				writeFileMode(t, filepath.Join(root, m[4]), []byte{0x00, 'B', 'I', 'N', 'S', 'E', 'N', 'T', 'I', 'N', 'E', 'L', 0xff, 0xfe}, 0o644)
				writeText(t, filepath.Join(root, m[5]), "check one\ncheck three\n")
				writeText(t, filepath.Join(root, "README.md"), "Checkout README\n")
				w.in.Candidate.Protected = []string{m[5]}
				w.in.Candidate.AllowedProtected = []project.ProtectedEdit{{Path: m[5], Reason: "run the new suite"}}
				refreshTree(t, &w.in)
			},
		},
		{
			re: regexp.MustCompile(`^review material is built for the ordinary Intent$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				w.mat, w.matErr = review.MaterialOf(w.in)
				if w.matErr != nil {
					t.Fatalf("MaterialOf failed: %v", w.matErr)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material catalog records changed "([^"]+)", deleted "([^"]+)", added "([^"]+)", added "([^"]+)", and changed the allowed protected file$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				statuses := map[string]string{}
				for _, entry := range w.mat.Files {
					p, _ := entry["path"].(string)
					s, _ := entry["status"].(string)
					statuses[p] = s
					sha, _ := entry["sha256"].(string)
					mode, _ := entry["mode"].(string)
					object, _ := entry["git_object"].(string)
					size, okBytes := entry["bytes"].(int)
					if sha == "" || mode == "" || object == "" || !okBytes || size <= 0 {
						t.Fatalf("incomplete catalog entry for %s: %+v", p, entry)
					}
					if p == m[3] && (sha != sha256Hex([]byte("hello added\n")) || size != len("hello added\n")) {
						t.Fatalf("wrong hash/size for %s: sha=%s size=%d", p, sha, size)
					}
				}
				want := map[string]string{m[1]: "changed", m[2]: "deleted", m[3]: "added", m[4]: "added", w.in.Candidate.AllowedProtected[0].Path: "changed"}
				for p, ws := range want {
					if statuses[p] != ws {
						t.Fatalf("catalog status for %s: got %q want %q", p, statuses[p], ws)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material source contains the diff of "([^"]+)" and "([^"]+)", a diff-first summary for "([^"]+)", a binary marker for "([^"]+)", and the full diff of the allowed protected file$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				src := w.mat.Source
				allowed := w.in.Candidate.AllowedProtected[0].Path
				for _, want := range []string{"diff --git a/" + m[1], "-before", "+after", "diff --git a/" + m[2], m[3] + " (added; mode 100644)", "read in checkout", m[4], "(binary)", "diff --git a/" + allowed, " check one\n-check two\n+check three\n"} {
					if !strings.Contains(src, want) {
						t.Fatalf("source missing %q:\n%s", want, src)
					}
				}
				if strings.Contains(src, "hello added") {
					t.Fatalf("diff-first source embedded full added file content:\n%s", src)
				}
				if strings.Contains(src, "BINSENTINEL") {
					t.Fatalf("source leaked binary bytes")
				}
				fullIn := w.in
				fullIn.FullContext = true
				fullMat, err := review.MaterialOf(fullIn)
				if err != nil {
					t.Fatalf("MaterialOf(FullContext) failed: %v", err)
				}
				if !strings.Contains(fullMat.Source, "hello added") {
					t.Fatalf("full-context source missing added file content:\n%s", fullMat.Source)
				}
				if len(src) >= len(fullMat.Source) {
					t.Fatalf("diff-first source (%d) not smaller than full-context (%d)", len(src), len(fullMat.Source))
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material authority lists the allowed protected edit with its reason$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				const want = "Allowed protected edits (approved by this Intent; edit only for the stated reason and preserve every check):\n- guard.sh: run the new suite\n"
				if !strings.Contains(w.mat.Authority, want) {
					t.Fatalf("authority got %q, want %q", w.mat.Authority, want)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material authority contains start README and testing rules, and switches to checkout README when README is protected$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if !strings.Contains(w.mat.Authority, "Start README") || strings.Contains(w.mat.Authority, "Checkout README") {
					t.Fatalf("ordinary authority should read start README:\n%s", w.mat.Authority)
				}
				if !strings.Contains(w.mat.Authority, "# Testing rules (docs/testing-rules.md)") {
					t.Fatalf("ordinary authority missing testing rules")
				}
				marked := w.in
				marked.Evidence.Commands.Fix = []string{"marker-fix"}
				marked.Evidence.Commands.Checks = []project.Check{{Name: "marker-check", Run: "marker-command"}}
				marked.Evidence.Commands.Acceptance = "marker-accept"
				mMarked, err := review.MaterialOf(marked)
				if err != nil {
					t.Fatal(err)
				}
				for _, want := range []string{w.in.Intent.Text, "Scenario: Ok", "marker-fix", "marker-command", "marker-accept", w.in.Candidate.Protected[0]} {
					if !strings.Contains(mMarked.Authority, want) {
						t.Fatalf("ordinary authority missing %q", want)
					}
				}
				inProt := w.in
				inProt.Candidate.Protected = append(slices.Clone(w.in.Candidate.Protected), "README.md")
				mProt, err := review.MaterialOf(inProt)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(mProt.Authority, "Checkout README") {
					t.Fatalf("protected README authority did not read checkout README:\n%s", mProt.Authority)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material authority carries each living model and feature whole under its path and no committed Intent model$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				const want = "\n# spec/features/review.feature\n\nFeature: living review\n\n\n# spec/quint/custody.qnt\n\nmodule custody_living {}\n\n"
				if !strings.Contains(w.mat.Authority, want) {
					t.Fatalf("authority: got %q, want it to contain %q", w.mat.Authority, want)
				}
				for _, absent := range []string{"committed_intent_model", "committed_cached_model"} {
					if strings.Contains(w.mat.Authority, absent) {
						t.Fatalf("authority: got %q, want it without %q", w.mat.Authority, absent)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with a request Intent containing locked-copy and design-reference fences and no acceptance feature$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Request fix\n\nSlug: req\nModel: not applicable — the request is the whole contract\n\n## Request\nFix the bug.\n\n```kogen-locked-copy\n[{\"requirement\":\"lock\",\"surface\":\"home\",\"copy\":\"Save\",\"role\":\"button\",\"name\":\"Save\"}]\n```\n\n```kogen-design-reference\n[{\"file\":\"ref.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"cap.png\"}]\n```\n"
				w.in, w.env = makeRepoInput(t, "req", intent, "", map[string]string{
					"README.md": "Repo README\n",
					"app.txt":   "v1\n",
				}, map[string][]byte{"app.txt": []byte("v2\n")}, nil)
			},
		},
		{
			re: regexp.MustCompile(`^review material is built for the request Intent$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				w.mat, w.matErr = review.MaterialOf(w.in)
				if w.matErr != nil {
					t.Fatalf("MaterialOf request intent: %v", w.matErr)
				}
			},
		},
		{
			re: regexp.MustCompile(`^IsRequestIntent recognizes the request Intent and rejects a non-request Intent$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if !review.IsRequestIntent(w.in.Intent.Text) {
					t.Fatal("IsRequestIntent returned false for request Intent")
				}
				nonReq := "# Ordinary\n\nSlug: ord\nModel: not applicable — simple\n\n## Request\nText.\n"
				noSection := "# Plain\n\nModel: not applicable — the request is the whole contract\n\n## Notes\nText.\n"
				if review.IsRequestIntent(noSection) {
					t.Fatal("IsRequestIntent accepted an Intent without a Request section")
				}
				if review.IsRequestIntent(nonReq) {
					t.Fatal("IsRequestIntent returned true for non-request model line")
				}
				afterH2 := "# Late\n\n## Request\nModel: not applicable — the request is the whole contract\n"
				if review.IsRequestIntent(afterH2) {
					t.Fatal("IsRequestIntent accepted model line after first H2")
				}
			},
		},
		{
			re: regexp.MustCompile(`^the lean authority omits README, testing rules, acceptance section, locked-copy guidance, and design-reference guidance$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				rest := strings.Replace(w.mat.Authority, w.in.Intent.Text, "", 1)
				for _, forbidden := range []string{
					"# Project instructions (README.md)",
					"# Testing rules (docs/testing-rules.md)",
					"# acceptance.feature",
					"kogen-locked-copy",
					"kogen-design-reference",
				} {
					if strings.Contains(rest, forbidden) {
						t.Fatalf("lean authority unexpectedly contained %q", forbidden)
					}
				}
				if _, probs, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[]}`), nil); err != nil || probs != nil {
					t.Fatalf("request Intent should not activate locked-copy/design-reference checks: probs=%v err=%v", probs, err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with a non-request Intent whose acceptance feature is absent$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Pure removal\n\nSlug: rem\nModel: not applicable — removal\nAcceptance:\n"
				w.in, w.env = makeRepoInput(t, "rem", intent, "", map[string]string{"app.txt": "x\n"}, map[string][]byte{"app.txt": []byte("y\n")}, nil)
			},
		},
		{
			re: regexp.MustCompile(`^the material authority contains the pure-removal acceptance notice$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				_, after, ok := strings.Cut(w.mat.Authority, "# acceptance.feature\n")
				if !ok {
					t.Fatalf("missing # acceptance.feature section:\n%s", w.mat.Authority)
				}
				body, _, _ := strings.Cut(after, "\n# ")
				if strings.TrimSpace(body) == "" {
					t.Fatalf("empty pure-removal notice:\n%s", w.mat.Authority)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the acceptance feature path is replaced by a directory$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if err := os.MkdirAll(filepath.Join(w.in.Candidate.Root, project.FeaturePath("rem")), 0o755); err != nil {
					t.Fatal(err)
				}
				_, w.matErr = review.MaterialOf(w.in)
			},
		},
		{
			re: regexp.MustCompile(`^building review material fails with an error$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.matErr == nil {
					t.Fatal("expected MaterialOf error for unreadable acceptance.feature")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with a single-line file exceeding 4096 bytes and a short file$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				pad := strings.Repeat("alpha,", 400)
				longStart := "[" + pad + "OLD_TOKEN," + pad + "]\n"
				withinPad := strings.Repeat("b", 4080)
				withinStart := withinPad + "OLD_WITHIN\n"
				intent := "# Shorten\n\nSlug: sh\nModel: not applicable — shorten\n"
				w.in, w.env = makeRepoInput(t, "sh", intent, "Feature: Sh\n  Scenario: Ok\n    Then ok\n", map[string]string{
					"long.json":  longStart,
					"within.txt": withinStart,
					"short.txt":  "line1\n",
				}, nil, nil)
				w.checks = map[string]any{"withinStart": strings.TrimSuffix(withinStart, "\n")}
			},
		},
		{
			re: regexp.MustCompile(`^the candidate changes one token inside the long line and edits the short file$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				pad := strings.Repeat("alpha,", 400)
				writeText(t, filepath.Join(w.in.Candidate.Root, "long.json"), "["+pad+"NEW_TOKEN,"+pad+"]\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, "short.txt"), "line2\n")
				refreshTree(t, &w.in)
			},
		},
		{
			re: regexp.MustCompile(`^the long-file diff is shortened with the shortening notice and keeps both removed and added tokens$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				before, after, ok := strings.Cut(w.mat.Source, "diff --git a/long.json")
				if !ok {
					t.Fatalf("missing long.json diff")
				}
				lines := strings.Split(strings.TrimSuffix(before, "\n"), "\n")
				prev := strings.TrimSpace(lines[len(lines)-1])
				if prev == "" || strings.HasPrefix(prev, "#") {
					t.Fatalf("missing shortening notice before long.json diff: prev=%q", prev)
				}
				block, _, _ := strings.Cut(after, "diff --git ")
				for _, want := range []string{"\n-OLD_TOKEN\n", "\n+NEW_TOKEN\n"} {
					if !strings.Contains(block, want) {
						t.Fatalf("shortened diff missing piece %q", want)
					}
				}
				if strings.Count(block, "alpha,") >= 400 {
					t.Fatalf("shortened diff did not trim long unchanged runs")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a short-only candidate diff has no shortening notice$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				pad := strings.Repeat("alpha,", 400)
				writeText(t, filepath.Join(w.in.Candidate.Root, "long.json"), "["+pad+"OLD_TOKEN,"+pad+"]\n")
				withinPad := strings.Repeat("b", 4080)
				writeText(t, filepath.Join(w.in.Candidate.Root, "within.txt"), withinPad+"NEW_WITHIN\n")
				refreshTree(t, &w.in)
				mShort, err := review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
				before, after, ok := strings.Cut(mShort.Source, "diff --git a/short.txt")
				if !ok {
					t.Fatalf("missing short.txt diff")
				}
				lines := strings.Split(strings.TrimSuffix(before, "\n"), "\n")
				if prev := strings.TrimSpace(lines[len(lines)-1]); prev != "" {
					t.Fatalf("short-only diff unexpectedly prefixed with %q", prev)
				}
				if !strings.Contains(after, "-"+w.checks["withinStart"].(string)) {
					t.Fatalf("4090-byte line within 4096 bytes was unexpectedly shortened")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with "([^"]+)", "([^"]+)", and "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Shared\n\nSlug: sup\nModel: not applicable — sup\n"
				w.in, w.env = makeRepoInput(t, "sup", intent, "Feature: Sup\n  Scenario: Ok\n    Then ok\n", map[string]string{
					m[1]:                         "package support\n",
					m[2]:                         "module example.com/demo\n\ngo 1.27.2\n\nrequire example.com/dep v1.0.0\n",
					m[3]:                         "{\"name\":\"demo\",\"version\":\"1.0.0\",\"dependencies\":{\"dep\":\"^1.0.0\"}}\n",
					"test/test_helper.rb":        "one\n",
					"test/support/old_helper.go": "package support\nfunc HelperA() int { return 1 }\nfunc HelperB() int { return 2 }\nfunc HelperC() int { return 3 }\n",
				}, nil, nil)
			},
		},
		{
			re: regexp.MustCompile(`^the candidate edits "([^"]+)" and adds a non-version script to "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), "package support\nvar X = 1\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, "test/test_helper.rb"), "two\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, m[2]), "{\"name\":\"demo\",\"version\":\"1.0.0\",\"scripts\":{\"test\":\"true\"},\"dependencies\":{\"dep\":\"^1.0.0\"}}\n")
				if err := os.Rename(filepath.Join(w.in.Candidate.Root, "test/support/old_helper.go"), filepath.Join(w.in.Candidate.Root, "test/support/new_helper.go")); err != nil {
					t.Fatal(err)
				}
				refreshTree(t, &w.in)
			},
		},
		{
			re: regexp.MustCompile(`^the material source reports shared test support changed for "([^"]+)" and "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				want := "shared test support changed: " + m[1] + ", " + m[2] + ", test/test_helper.rb\n"
				idx := strings.Index(w.mat.Source, want)
				diffIdx := strings.Index(w.mat.Source, "# Diff of")
				if idx < 0 || diffIdx < 0 || idx > diffIdx {
					t.Fatalf("source missing prefix %q before diff:\n%s", want, w.mat.Source)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the candidate instead makes only plain version bumps in "([^"]+)" and "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				writeText(t, filepath.Join(w.in.Candidate.Root, "test/support/helper.go"), "package support\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, "test/test_helper.rb"), "one\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), "module example.com/demo\n\ngo 1.27.2\n\nrequire example.com/dep v1.1.0\n")
				writeText(t, filepath.Join(w.in.Candidate.Root, m[2]), "{\"name\":\"demo\",\"version\":\"1.0.1\",\"dependencies\":{\"dep\":\"^1.2.0\"}}\n")
				refreshTree(t, &w.in)
			},
		},
		{
			re: regexp.MustCompile(`^the material source omits the shared test support warning$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if strings.Contains(w.mat.Source, "shared test support changed:") {
					t.Fatalf("plain version bumps triggered shared test support warning:\n%s", w.mat.Source)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with a design-reference Intent$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Screen\n\nSlug: scr\nModel: not applicable — screen\n\n```kogen-design-reference\n[{\"file\":\"ref.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"cap.png\"}]\n```\n"
				w.in, w.env = makeRepoInput(t, "scr", intent, "Feature: Scr\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
			},
		},
		{
			re: regexp.MustCompile(`^review material is built with no "([^"]+)" and with a non-executable "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				var err error
				w.mat, err = review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
				screenPath := filepath.Join(w.in.Candidate.Root, m[2])
				if err := os.MkdirAll(screenPath, 0o755); err != nil {
					t.Fatal(err)
				}
				mDir, err := review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(mDir.Authority, "# Screen review") {
					t.Fatal("screen review block appeared for directory scripts/screen")
				}
				if err := os.Remove(screenPath); err != nil {
					t.Fatal(err)
				}
				writeFileMode(t, screenPath, []byte("#!/bin/sh\n"), 0o644)
				w.matAlt, err = review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^neither material authority contains the screen review guidance$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if strings.Contains(w.mat.Authority, "# Screen review") || strings.Contains(w.matAlt.Authority, "# Screen review") {
					t.Fatal("screen review block should not appear without executable scripts/screen")
				}
			},
		},
		{
			re: regexp.MustCompile(`^"([^"]+)" is made executable and review material is built$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if err := os.Chmod(filepath.Join(w.in.Candidate.Root, m[1]), 0o755); err != nil {
					t.Fatal(err)
				}
				var err error
				w.mat, err = review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the material authority contains the screen review guidance$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				plain := w.in
				plain.Intent.Text = "# Screen\n\nSlug: scr\nModel: not applicable — screen\n"
				mPlain, err := review.MaterialOf(plain)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(mPlain.Authority, "# Screen review") {
					t.Fatal("screen review block appears without a design reference")
				}
				reqIn := w.in
				reqIn.Intent.Text = "# Screen\n\nSlug: scr\nModel: not applicable — the request is the whole contract\n\n## Request\nFix.\n\n```kogen-design-reference\n[{\"file\":\"ref.png\",\"sha256\":\"abc\",\"governs\":\"layout\",\"capture\":\"cap.png\"}]\n```\n"
				mReq, err := review.MaterialOf(reqIn)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(mReq.Authority, "# Screen review") {
					t.Fatal("screen review block appears for a request Intent")
				}
				_, after, ok := strings.Cut(w.mat.Authority, "# Screen review\n")
				if !ok || strings.TrimSpace(after) == "" {
					t.Fatalf("screen review authority missing # Screen review body")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review repository with "([^"]+)" containing "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Know\n\nSlug: kn\nModel: not applicable — know\n"
				w.in, w.env = makeRepoInput(t, "kn", intent, "Feature: Kn\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), m[2]+"\n")
				w.in2, w.env2 = makeRepoInput(t, "kn", intent, "Feature: Kn\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
			},
		},
		{
			re: regexp.MustCompile(`^native review runs to approval with and without the knowledge file$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				w.env.answers = []*provider.Response{submitCall(`{"verdict":"approve","findings":[]}`)}
				w.res1, w.err1 = review.Independent{}.Review(context.Background(), w.in, w.env)
				if w.err1 != nil {
					t.Fatalf("review with knowledge failed: %v", w.err1)
				}
				w.env2.answers = []*provider.Response{submitCall(`{"verdict":"approve","findings":[]}`)}
				w.res2, w.err2 = review.Independent{}.Review(context.Background(), w.in2, w.env2)
				if w.err2 != nil {
					t.Fatalf("review without knowledge failed: %v", w.err2)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the review with knowledge delivers the knowledge header and text, while the review without it does not$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				in1 := w.env.requests[0].Input
				in2 := w.env2.requests[0].Input
				if len(in1) != len(in2)+1 {
					t.Fatalf("knowledge messages: got len %d, want %d", len(in1), len(in2)+1)
				}
				knowledge, _ := in1[1].(map[string]any)
				content, _ := knowledge["content"].(string)
				if knowledge["role"] != "user" || !strings.HasPrefix(content, "Knowledge for the Review phase") || !strings.Contains(content, "Keep API stable.") {
					t.Fatalf("message after the authority: got %+v, want the user knowledge message", knowledge)
				}
				if strings.Contains(mustJSON(t, in2), "Knowledge for the Review phase") {
					t.Fatalf("review without knowledge unexpectedly included message")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout with changed file "([^"]+)" and an outside symlink target$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Val\n\nSlug: val\nModel: not applicable — val\n"
				w.in, w.env = makeRepoInput(t, "val", intent, "Feature: Val\n  Scenario: Ok\n    Then ok\n", map[string]string{
					m[1]:       "line1\nline2\n",
					"a/dup.go": "a\n",
					"b/dup.go": "b\n",
				}, map[string][]byte{
					m[1]:       []byte("line1\nline2-edited\n"),
					"a/dup.go": []byte("a2\n"),
					"b/dup.go": []byte("b2\n"),
				}, nil)
				outside := filepath.Join(t.TempDir(), "secret.txt")
				writeText(t, outside, "outside\n")
				w.outsideLink = "escape.txt"
				if err := os.Symlink(outside, filepath.Join(w.in.Candidate.Root, w.outsideLink)); err != nil {
					t.Fatal(err)
				}
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^invalid verdicts are validated for bad verdict, non-array findings, float line, blank path, line zero, past-EOF line, blank message, parent escape, symlink escape, and suffix typo "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				cases := map[string]string{
					"bad_verdict":       `{"verdict":"maybe","findings":[]}`,
					"bad_findings":      `{"verdict":"approve","findings":"none"}`,
					"nonobject_finding": `{"verdict":"approve","findings":["oops"]}`,
					"missing_path":      `{"verdict":"approve","findings":[{"line":1,"severity":"note","message":"x"}]}`,
					"nonstring_path":    `{"verdict":"approve","findings":[{"path":123,"line":1,"severity":"note","message":"x"}]}`,
					"missing_message":   `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":1,"severity":"note"}]}`,
					"nonstring_message": `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":1,"severity":"note","message":123}]}`,
					"float_line":        `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":1.5,"severity":"note","message":"x"}]}`,
					"blank_path":        `{"verdict":"approve","findings":[{"path":"   ","line":1,"severity":"note","message":"x"}]}`,
					"line_zero":         `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":0,"severity":"note","message":"x"}]}`,
					"past_eof":          `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":99,"severity":"note","message":"x"}]}`,
					"blank_message":     `{"verdict":"approve","findings":[{"path":"sub/widget.go","line":1,"severity":"note","message":"   "}]}`,
					"abs_path":          `{"verdict":"approve","findings":[{"path":"/etc/hosts","line":1,"severity":"note","message":"x"}]}`,
					"parent_escape":     `{"verdict":"approve","findings":[{"path":"../outside.txt","line":1,"severity":"note","message":"x"}]}`,
					"symlink_escape":    `{"verdict":"approve","findings":[{"path":"` + w.outsideLink + `","line":1,"severity":"note","message":"x"}]}`,
					"suffix_typo":       `{"verdict":"approve","findings":[{"path":"` + m[1] + `","line":1,"severity":"note","message":"x"}]}`,
					"ambiguous_suffix":  `{"verdict":"approve","findings":[{"path":"dup.go","line":1,"severity":"note","message":"x"}]}`,
				}
				for name, raw := range cases {
					v, probs, err := review.Validate(w.in, w.env, decodeMap(t, raw), nil)
					if err != nil {
						t.Fatalf("case %s unexpected err: %v", name, err)
					}
					w.checks[name] = probs
					if v != nil {
						t.Fatalf("case %s unexpectedly accepted", name)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^each invalid submission is refused and the suffix typo refusal suggests "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for name, raw := range w.checks {
					probs := raw.([]string)
					if len(probs) == 0 {
						t.Fatalf("case %s had zero problems", name)
					}
				}
				typo := strings.Join(w.checks["suffix_typo"].([]string), "\n")
				if !strings.Contains(typo, "; did you mean "+m[1]) {
					t.Fatalf("suffix typo refusal %q missing did-you-mean %q", typo, m[1])
				}
				ambig := strings.Join(w.checks["ambiguous_suffix"].([]string), "\n")
				if strings.Contains(ambig, "; did you mean ") {
					t.Fatalf("ambiguous suffix unexpectedly suggested a match: %q", ambig)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout with changed file "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Val\n\nSlug: val\nModel: not applicable — val\n"
				w.in, w.env = makeRepoInput(t, "val", intent, "Feature: Val\n  Scenario: Ok\n    Then ok\n", map[string]string{
					m[1]: "one\ntwo\n",
				}, map[string][]byte{m[1]: []byte("one\nchanged\n")}, nil)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^approve with a blocking finding and changes with only note findings are validated$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				_, p1, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"bug"}]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, p2, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"changes","cannot_repair":"blocked","findings":[{"path":"app.txt","line":2,"severity":"note","message":"nit"}]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				w.checks["approve_blocking"] = p1
				w.checks["changes_notes"] = p2
			},
		},
		{
			re: regexp.MustCompile(`^approve names the blocking finding and changes names the note finding and correction route$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				ab := strings.Join(w.checks["approve_blocking"].([]string), "\n")
				if !strings.Contains(ab, "app.txt:1") {
					t.Fatalf("approve blocking refusal did not name app.txt:1: %s", ab)
				}
				cn := strings.Join(w.checks["changes_notes"].([]string), "\n")
				if !strings.Contains(cn, "app.txt:2") || !strings.Contains(cn, "blocking") || !strings.Contains(cn, "approve") {
					t.Fatalf("changes notes refusal missing location/route: %s", cn)
				}
				if v, p, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"changes","cannot_repair":"blocked","findings":[]}`), nil); err != nil || v != nil || len(p) == 0 {
					t.Fatalf("changes with zero findings expected refusal: v=%+v p=%v err=%v", v, p, err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a valid changes submission repeats identical findings and supplies 55 blocking and 52 note findings$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				var findings []any
				findings = append(findings,
					map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "blocked boundary 0"},
					map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": "  blocked boundary 0  "},
				)
				for i := 1; i < 55; i++ {
					findings = append(findings, map[string]any{"path": "app.txt", "line": 1, "severity": "blocking", "message": fmt.Sprintf("blocked boundary %d", i)})
				}
				for i := 0; i < 52; i++ {
					findings = append(findings, map[string]any{"path": "app.txt", "line": 2, "severity": "note", "message": fmt.Sprintf("note %d", i)})
				}
				args := map[string]any{"verdict": "changes", "cannot_repair": "blocked boundary", "findings": findings}
				v, probs, err := review.Validate(w.in, w.env, args, nil)
				if err != nil || probs != nil || v == nil {
					t.Fatalf("unexpected refusal: probs=%v err=%v", probs, err)
				}
				w.checks["capped_verdict"] = v
			},
		},
		{
			re: regexp.MustCompile(`^duplicates collapse and 50 blocking and 50 note findings are kept with dropped counts 5 and 2$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				v := w.checks["capped_verdict"].(*review.Verdict)
				bCount, nCount := 0, 0
				for _, f := range v.Findings {
					if f["severity"] == "blocking" {
						bCount++
					} else if f["severity"] == "note" {
						nCount++
					}
				}
				var blockers, notes []string
				for _, f := range v.Findings {
					if f["severity"] == "blocking" {
						blockers = append(blockers, strings.TrimSpace(f["message"].(string)))
					} else if f["severity"] == "note" {
						notes = append(notes, strings.TrimSpace(f["message"].(string)))
					}
				}
				if len(blockers) != 50 || blockers[0] != "blocked boundary 0" || blockers[49] != "blocked boundary 49" {
					t.Fatalf("kept blocking findings not in submitted order: len=%d", len(blockers))
				}
				if len(notes) != 50 || notes[0] != "note 0" || notes[49] != "note 49" {
					t.Fatalf("kept note findings not in submitted order: len=%d", len(notes))
				}
				if bCount != 50 || nCount != 50 || v.Dropped == nil || v.Dropped.Blocking != 5 || v.Dropped.Note != 2 {
					t.Fatalf("got blocking=%d note=%d dropped=%+v", bCount, nCount, v.Dropped)
				}
			},
		},
		{
			re: regexp.MustCompile(`^native validate checks approve with cannot_repair, changes without cannot_repair, changes whose blocking finding omits cannot_repair, and changes whose blocking finding includes cannot_repair$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				runCase := func(name, raw string) {
					v, probs, err := review.Validate(w.in, w.env, decodeMap(t, raw), nil)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					w.checks[name] = []any{v, probs}
				}
				runCase("approve_cr", `{"verdict":"approve","cannot_repair":"not allowed","findings":[]}`)
				runCase("changes_missing_cr", `{"verdict":"changes","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"defect"}]}`)
				runCase("changes_blank_cr", `{"verdict":"changes","cannot_repair":"   ","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"defect"}]}`)
				runCase("changes_unquoted_cr", `{"verdict":"changes","cannot_repair":"protected baseline conflict","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"different text"}]}`)
				runCase("changes_ok_cr", `{"verdict":"changes","cannot_repair":"Protected Baseline Conflict","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"cannot fix due to protected baseline conflict"}]}`)
			},
		},
		{
			re: regexp.MustCompile(`^only changes with cannot_repair echoed in a blocking finding is accepted$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for _, bad := range []string{"approve_cr", "changes_missing_cr", "changes_blank_cr", "changes_unquoted_cr"} {
					res := w.checks[bad].([]any)
					if res[0].(*review.Verdict) != nil || len(res[1].([]string)) == 0 {
						t.Fatalf("expected refusal for %s", bad)
					}
				}
				okRes := w.checks["changes_ok_cr"].([]any)
				if okRes[0].(*review.Verdict) == nil || len(okRes[1].([]string)) != 0 {
					t.Fatalf("expected acceptance for changes_ok_cr, got probs=%v", okRes[1])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout with passed and failed probes, acceptance scenarios, and configured checks$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Reqs\n\nSlug: reqs\nModel: not applicable — reqs\n"
				w.in, w.env = makeRepoInput(t, "reqs", intent, "Feature: Reqs\n  Scenario: First\n    Given shared step\n    Then unique one\n  Scenario: Second\n    Given shared step\n    Then unique two\n", map[string]string{
					"app.txt": "a\n",
				}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				zero, one := 0, 1
				tree := w.in.Candidate.Tree
				w.in.Evidence.Pass = verify.Pass{
					N: 1, Clean: true, Green: true, Tree: tree,
					Checks: []verify.CommandResult{
						{Name: "unit", Command: "go test ./...", Status: 0},
						{Name: "lint", Command: "go vet ./...", Status: 1},
					},
					Acceptance: &verify.Acceptance{
						Scenarios: []verify.ScenarioResult{
							{Name: "First", Status: "passed", Steps: []verify.StepRecord{{Text: "shared step"}, {Text: "unique one"}}},
							{Name: "Second", Status: "failed", Steps: []verify.StepRecord{{Text: "shared step"}, {Text: "unique two"}}},
						},
					},
				}
				sess := review.Session{
					Listed: []string{"Prior requirement"},
					ProbeRuns: []review.ProbeRun{
						{Ref: "probe-1", Command: "cat app.txt", Status: &zero, Tree: tree},
						{Ref: "probe-2", Command: "grep missing app.txt", Status: &one, Tree: tree},
						{Ref: "probe-3", Command: "echo unrelated", Status: &zero, Tree: tree},
						{Ref: "probe-4", Command: "head -n 1 app.txt", Status: &zero, Tree: "stale-tree-hash"},
					},
				}
				raw, err := sess.Encode()
				if err != nil {
					t.Fatal(err)
				}
				pass := w.in.Evidence.Pass
				w.in.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Session: raw}
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^requirement verdicts are validated for unmet approve, evidence none, bad probes, valid exact and ref probes, ambiguous or failed acceptance, valid acceptance, failed or unknown checks, valid check, duplicate merging, dropped prior requirement, and unquoted unmet changes$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				check := func(name string, raw string, wantAccept bool) {
					v, probs, err := review.Validate(w.in, w.env, decodeMap(t, raw), nil)
					if err != nil {
						t.Fatalf("%s: unexpected err %v", name, err)
					}
					if wantAccept && (v == nil || len(probs) > 0) {
						t.Fatalf("%s: expected accept, got probs=%v", name, probs)
					}
					if !wantAccept && (v != nil || len(probs) == 0) {
						t.Fatalf("%s: expected refusal, got verdict=%+v", name, v)
					}
					w.checks[name] = v
				}
				priorOK := `{"requirement":"Prior requirement","evidence":"check","ref":"unit","met":true}`
				check("unmet_approve", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"check","ref":"unit","met":false}]}`, false)
				check("evidence_none", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"none","ref":"","met":true}]}`, false)
				check("probe_unrun", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"ls app.txt","met":true}]}`, false)
				check("probe_failed", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"grep missing app.txt","met":true}]}`, false)
				check("probe_irrelevant", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"echo unrelated","met":true}]}`, false)
				check("probe_stale", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"probe-4","met":true}]}`, false)
				check("probe_exact_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"cat app.txt","met":true}]}`, true)
				check("probe_ref_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"probe","ref":"probe-1","met":true}]}`, true)
				check("acc_ambiguous", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"shared step","met":true}]}`, false)
				check("acc_failed", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"Second","met":true}]}`, false)
				check("acc_unknown", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"NoSuchScenario","met":true}]}`, false)
				check("acc_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"First","met":true}]}`, true)
				check("acc_unique_step_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"unique one","met":true}]}`, true)
				check("chk_failed", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"check","ref":"lint","met":true}]}`, false)
				check("chk_unknown", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"check","ref":"missing","met":true}]}`, false)
				check("chk_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`]}`, true)
				staleIn := w.in
				staleIn.Evidence.Pass.Tree = "stale-pass-tree"
				if v, p, err := review.Validate(staleIn, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`]}`), nil); err != nil || v != nil || len(p) == 0 {
					t.Fatalf("stale check expected refusal: v=%+v p=%v err=%v", v, p, err)
				}
				if v, p, err := review.Validate(staleIn, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"R1","evidence":"acceptance","ref":"First","met":true}]}`), nil); err != nil || v != nil || len(p) == 0 {
					t.Fatalf("stale acceptance expected refusal: v=%+v p=%v err=%v", v, p, err)
				}
				check("dup_merge_ok", `{"verdict":"approve","findings":[],"requirements":[`+priorOK+`,{"requirement":"  my   req  ","evidence":"check","ref":"unit","met":true},{"requirement":"My Req","evidence":"check","ref":"unit","met":true}]}`, true)
				if v := w.checks["dup_merge_ok"].(*review.Verdict); len(v.Requirements) != 2 {
					t.Fatalf("duplicate requirements did not collapse: %+v", v.Requirements)
				}
				check("dup_merge_unmet_wins", `{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected failure for my req"}],"requirements":[{"requirement":"  my   req  ","evidence":"check","ref":"unit","met":true},{"requirement":"My Req","evidence":"check","ref":"lint","met":false}]}`, true)
				if v := w.checks["dup_merge_unmet_wins"].(*review.Verdict); len(v.Requirements) != 1 || v.Requirements[0].Met {
					t.Fatalf("duplicate merge did not keep met=false: %+v", v.Requirements)
				}
				check("dropped_prior", `{"verdict":"approve","findings":[],"requirements":[{"requirement":"Other","evidence":"check","ref":"unit","met":true}]}`, false)
				check("changes_unquoted_unmet", `{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected failure"}],"requirements":[{"requirement":"Must keep order","evidence":"check","ref":"lint","met":false}]}`, false)
				check("changes_quoted_unmet", `{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected failure for Must keep order"}],"requirements":[{"requirement":"Must keep order","evidence":"check","ref":"lint","met":false}]}`, true)
			},
		},
		{
			re: regexp.MustCompile(`^every invalid requirement citation is refused and every valid citation is accepted with duplicate merging and retention enforced$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.checks["probe_ref_ok"] == nil || w.checks["acc_ok"] == nil || w.checks["changes_quoted_unmet"] == nil {
					t.Fatal("expected valid requirement verdicts recorded")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout reporting two unread pinned source parts$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Unread\n\nSlug: ur\nModel: not applicable — ur\n"
				w.in, w.env = makeRepoInput(t, "ur", intent, "Feature: Ur\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				w.env.unread = []string{"part-1.json", "part-2.json"}
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^native validate checks an otherwise valid approve verdict and changes verdict$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				approveArgs := `{"verdict":"approve","findings":[]}`
				changesArgs := `{"verdict":"changes","cannot_repair":"protected","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"protected"}]}`
				v1, p1, err := review.Validate(w.in, w.env, decodeMap(t, approveArgs), nil)
				if err != nil {
					t.Fatal(err)
				}
				v2, p2, err := review.Validate(w.in, w.env, decodeMap(t, changesArgs), nil)
				if err != nil {
					t.Fatal(err)
				}
				w.env.unread = nil
				v1c, p1c, err := review.Validate(w.in, w.env, decodeMap(t, approveArgs), nil)
				if err != nil {
					t.Fatal(err)
				}
				v2c, p2c, err := review.Validate(w.in, w.env, decodeMap(t, changesArgs), nil)
				if err != nil {
					t.Fatal(err)
				}
				w.checks["p1"] = []any{v1, p1, v1c, p1c}
				w.checks["p2"] = []any{v2, p2, v2c, p2c}
			},
		},
		{
			re: regexp.MustCompile(`^both verdicts are refused for unread pinned parts$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for _, k := range []string{"p1", "p2"} {
					r := w.checks[k].([]any)
					if r[0].(*review.Verdict) != nil || len(r[1].([]string)) == 0 {
						t.Fatalf("%s expected refusal while unread parts exist: %+v", k, r)
					}
					if r[2].(*review.Verdict) == nil || len(r[3].([]string)) != 0 {
						t.Fatalf("%s expected acceptance once unread parts cleared: %+v", k, r)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout whose Intent declares a locked copy obligation$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Lock\n\nSlug: lk\nModel: not applicable — lock\n\n```kogen-locked-copy\n[{\"requirement\":\"Primary CTA copy\",\"surface\":\"checkout footer\",\"copy\":\"Pay Now Secret\",\"role\":\"button\",\"name\":\"Pay Now Secret\"}]\n```\n"
				w.in, w.env = makeRepoInput(t, "lk", intent, "Feature: Lk\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				w.in.Evidence.Pass.Checks = []verify.CommandResult{{Name: "ui", Command: "true", Status: 0}}
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^approve is validated without the row, with wrong copy or non-string role, and with exact matching rendered fields$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				_, pMissing, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, pWrong, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[{"requirement":"Primary CTA copy","evidence":"check","ref":"ui","met":true,"rendered":{"surface":"checkout footer","copy":"Wrong","role":123,"name":"Pay Now Secret"}}]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				vOK, pOK, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[{"requirement":"Primary CTA copy","evidence":"check","ref":"ui","met":true,"rendered":{"surface":"checkout footer","copy":"Pay Now Secret","role":"button","name":"Pay Now Secret"}}]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, field := range []string{"surface", "name"} {
					rendered := map[string]any{"surface": "checkout footer", "copy": "Pay Now Secret", "role": "button", "name": "Pay Now Secret"}
					rendered[field] = "other"
					args := map[string]any{"verdict": "approve", "findings": []any{}, "requirements": []any{map[string]any{"requirement": "Primary CTA copy", "evidence": "check", "ref": "ui", "met": true, "rendered": rendered}}}
					if v, _, err := review.Validate(w.in, w.env, args, nil); err != nil || v != nil {
						t.Fatalf("wrong rendered %s accepted: %v", field, err)
					}
				}
				_, pMissField, err := review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[{"requirement":"Primary CTA copy","evidence":"check","ref":"ui","met":true,"rendered":{"role":"button","name":"Pay Now Secret"}}]}`), nil)
				if err != nil {
					t.Fatal(err)
				}
				nestedIn := w.in
				nestedIn.Intent.Text = "# Nested\n\nSlug: lk\nModel: not applicable — lock\n\n````markdown\n```kogen-locked-copy\n[{\"requirement\":\"Primary CTA copy\",\"surface\":\"checkout footer\",\"copy\":\"Pay Now Secret\",\"role\":\"button\",\"name\":\"Pay Now Secret\"}]\n```\n````\n"
				vNested, pNested, err := review.Validate(nestedIn, w.env, decodeMap(t, `{"verdict":"approve","findings":[],"requirements":[]}`), nil)
				if err != nil || vNested == nil || len(pNested) != 0 {
					t.Fatalf("nested locked-copy block should not be active: v=%+v p=%v err=%v", vNested, pNested, err)
				}
				w.checks["missing"] = pMissing
				w.checks["miss_field"] = pMissField
				w.checks["wrong"] = pWrong
				w.checks["ok_verdict"] = vOK
				w.checks["ok_probs"] = pOK
			},
		},
		{
			re: regexp.MustCompile(`^missing and mismatched rendered facts are refused without leaking the expected copy, and exact rendered facts are accepted$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				miss := strings.Join(w.checks["missing"].([]string), "\n")
				missField := strings.Join(w.checks["miss_field"].([]string), "\n")
				wrong := strings.Join(w.checks["wrong"].([]string), "\n")
				if len(miss) == 0 || !strings.Contains(wrong, "copy") || !strings.Contains(wrong, "role") || !strings.Contains(missField, "surface") || !strings.Contains(missField, "copy") {
					t.Fatalf("missing=%q missField=%q wrong=%q", miss, missField, wrong)
				}
				if strings.Contains(wrong, "Pay Now Secret") || strings.Contains(missField, "Pay Now Secret") {
					t.Fatalf("refusal leaked expected copy: wrong=%s missField=%s", wrong, missField)
				}
				if w.checks["ok_verdict"].(*review.Verdict) == nil || len(w.checks["ok_probs"].([]string)) != 0 {
					t.Fatalf("exact rendered match refused: %v", w.checks["ok_probs"])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a symlink at "([^"]+)" to an executable file adds no screen review guidance$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				screenPath := filepath.Join(w.in.Candidate.Root, m[1])
				target := screenPath + "-target"
				writeFileMode(t, target, []byte("#!/bin/sh\n"), 0o755)
				if err := os.Remove(screenPath); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, screenPath); err != nil {
					t.Fatal(err)
				}
				mat, err := review.MaterialOf(w.in)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(mat.Authority, "# Screen review") {
					t.Fatal("screen review block appeared for symlink " + m[1])
				}
			},
		},
		{
			re: regexp.MustCompile(`^the missing row refusal names "([^"]+)" and the surface "([^"]+)"$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				miss := strings.Join(w.checks["missing"].([]string), "\n")
				if !strings.Contains(miss, m[1]) || !strings.Contains(miss, m[2]) {
					t.Fatalf("missing row refusal does not name %q and surface %q: %s", m[1], m[2], miss)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a review validation checkout whose Intent declares a design reference with an accepted difference and a kept capture$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				refBytes := []byte("ref-png-bytes")
				capBytes := []byte("cap-png-bytes")
				refSHA := sha256Hex(refBytes)
				capSHA := sha256Hex(capBytes)
				intent := "# Design\n\nSlug: ds\nModel: not applicable — ds\n\n```kogen-design-reference\n[{\"file\":\"design/home.png\",\"sha256\":\"" + refSHA + "\",\"governs\":\"layout\",\"capture\":\"home.png\",\"accepted_differences\":[{\"difference\":\"Toolbar height is 4pt taller\",\"decision\":\"DEC-42\"}]}]\n```\n"
				w.in, w.env = makeRepoInput(t, "ds", intent, "Feature: Ds\n  Scenario: Ok\n    Then ok\n", map[string]string{
					"design/home.png": string(refBytes),
					"app.txt":         "a\n",
				}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				capRel := ".kogen/local/captures/home.png"
				writeFileMode(t, filepath.Join(w.in.Candidate.Root, capRel), capBytes, 0o644)
				w.in.Evidence.Pass.Acceptance = &verify.Acceptance{
					Captures: &verify.AcceptanceCaptures{
						Kept: []verify.KeptCapture{{Name: "home.png", Path: capRel, SHA256: capSHA, Tree: w.in.Candidate.Tree}},
					},
				}
				w.checks = map[string]any{"refSHA": refSHA, "capSHA": capSHA, "capRel": capRel}
			},
		},
		{
			re: regexp.MustCompile(`^approve is validated with missing row, wrong capture hash, unopened images, unaccepted difference, unbacked decision ID, and decision-backed accepted difference after view_image opens$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				refSHA := w.checks["refSHA"].(string)
				capSHA := w.checks["capSHA"].(string)
				capRel := w.checks["capRel"].(string)
				tree := w.in.Candidate.Tree

				openedInput := []any{
					map[string]any{"type": "function_call", "call_id": "v1", "name": "view_image", "arguments": `{"path":"design/home.png"}`},
					map[string]any{"type": "function_call_output", "call_id": "v1", "output": []any{map[string]any{"type": "input_image"}}},
					map[string]any{"type": "function_call", "call_id": "v2", "name": "view_image", "arguments": `{"path":"` + capRel + `"}`},
					map[string]any{"type": "function_call_output", "call_id": "v2", "output": []any{map[string]any{"type": "input_image"}}},
				}
				rowFull := func(rsha, csha, ctree, same string, diffs []string) map[string]any {
					return map[string]any{
						"verdict":  "approve",
						"findings": []any{},
						"design_references": []any{map[string]any{
							"file": "design/home.png", "reference_sha256": rsha,
							"capture_sha256": csha, "capture_tree": ctree,
							"same": same, "differences": func() []any {
								out := make([]any, len(diffs))
								for i, d := range diffs {
									out[i] = d
								}
								return out
							}(),
						}},
					}
				}
				row := func(csha, same string, diffs []string) map[string]any {
					return rowFull(refSHA, csha, tree, same, diffs)
				}
				_, w.checks["missing_row"], _ = review.Validate(w.in, w.env, decodeMap(t, `{"verdict":"approve","findings":[]}`), openedInput)
				_, w.checks["wrong_ref_sha"], _ = review.Validate(w.in, w.env, rowFull("deadbeef", capSHA, tree, "yes", nil), openedInput)
				_, w.checks["wrong_cap_sha"], _ = review.Validate(w.in, w.env, row("deadbeef", "yes", nil), openedInput)
				_, w.checks["wrong_cap_tree"], _ = review.Validate(w.in, w.env, rowFull(refSHA, capSHA, "wrong-tree", "yes", nil), openedInput)
				_, w.checks["unopened"], _ = review.Validate(w.in, w.env, row(capSHA, "yes", nil), nil)
				_, w.checks["only_ref_opened"], _ = review.Validate(w.in, w.env, row(capSHA, "yes", nil), openedInput[:2])
				_, w.checks["only_cap_opened"], _ = review.Validate(w.in, w.env, row(capSHA, "yes", nil), openedInput[2:])
				_, w.checks["unaccepted_diff"], _ = review.Validate(w.in, w.env, row(capSHA, "no", []string{"Missing icon"}), openedInput)
				_, w.checks["unbacked_decision"], _ = review.Validate(w.in, w.env, row(capSHA, "no", []string{"Toolbar height is 4pt taller"}), openedInput)

				nestedIn := w.in
				nestedIn.Intent.Text = "# Nested\n\nSlug: ds\nModel: not applicable — ds\n\n````markdown\n```kogen-design-reference\n[{\"file\":\"design/home.png\",\"sha256\":\"" + refSHA + "\",\"governs\":\"layout\",\"capture\":\"home.png\"}]\n```\n````\n"
				vNested, pNested, err := review.Validate(nestedIn, w.env, decodeMap(t, `{"verdict":"approve","findings":[]}`), nil)
				if err != nil || vNested == nil || len(pNested) != 0 {
					t.Fatalf("nested design-reference block should not be active: v=%+v p=%v err=%v", vNested, pNested, err)
				}

				writeText(t, filepath.Join(w.in.Candidate.Root, ".kogen/local/knowledge/review.md"), "# Review knowledge\n\n## Active omissions\n\n### Taller toolbar (DEC-42, accepted decision)\nAuthorized.\n")
				vOK, pOK, err := review.Validate(w.in, w.env, row(capSHA, "no", []string{"Toolbar height is 4pt taller"}), openedInput)
				if err != nil {
					t.Fatal(err)
				}
				w.checks["ok_verdict"] = vOK
				w.checks["ok_probs"] = pOK
			},
		},
		{
			re: regexp.MustCompile(`^every unverified or unaccepted case is refused and only the opened, matching, decision-backed approval is accepted$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for _, k := range []string{"missing_row", "wrong_ref_sha", "wrong_cap_sha", "wrong_cap_tree", "unopened", "only_ref_opened", "only_cap_opened", "unaccepted_diff", "unbacked_decision"} {
					probs := w.checks[k].([]string)
					if len(probs) == 0 {
						t.Fatalf("design reference case %s was unexpectedly accepted", k)
					}
				}
				v := w.checks["ok_verdict"].(*review.Verdict)
				if v == nil || len(w.checks["ok_probs"].([]string)) != 0 || len(v.AcceptedDifferences) != 1 {
					t.Fatalf("decision-backed approval failed: v=%+v probs=%v", v, w.checks["ok_probs"])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a valid encoded review session JSON value$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				raw, err := (review.Session{Role: project.Role{Provider: "chatgpt", Model: "m", Effort: "low"}}).Encode()
				if err != nil {
					t.Fatal(err)
				}
				w.sessionEncoded = raw
			},
		},
		{
			re: regexp.MustCompile(`^trailing JSON data is appended and decoded with DecodeSession$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				_, w.decodeCleanErr = review.DecodeSession(w.sessionEncoded)
				_, w.decodeTrailErr = review.DecodeSession(append(slices.Clone(w.sessionEncoded), []byte(` {"extra":1}`)...))
			},
		},
		{
			re: regexp.MustCompile(`^DecodeSession fails with an error while the clean session decodes$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.decodeCleanErr != nil {
					t.Fatalf("clean DecodeSession failed: %v", w.decodeCleanErr)
				}
				if w.decodeTrailErr == nil {
					t.Fatal("DecodeSession accepted trailing JSON")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a native review harness on a green candidate$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Life\n\nSlug: lif\nModel: not applicable — lif\n"
				w.in, w.env = makeRepoInput(t, "lif", intent, "Feature: Lif\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "start\n"}, map[string][]byte{"app.txt": []byte("candidate\n")}, nil)
				w.in2, w.env2 = makeRepoInput(t, "lif", intent, "Feature: Lif\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "start\n"}, map[string][]byte{"app.txt": []byte("candidate\n")}, nil)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^the reviewer approves unchanged and in a second run submits changes with cannot_repair in a blocking finding$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				w.env.answers = []*provider.Response{submitCall(`{"verdict":"approve","findings":[]}`)}
				w.res1, w.err1 = review.Independent{}.Review(context.Background(), w.in, w.env)
				w.env2.answers = []*provider.Response{submitCall(`{"verdict":"changes","cannot_repair":"protected baseline bug","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"cannot fix: protected baseline bug"}]}`)}
				w.res2, w.err2 = review.Independent{}.Review(context.Background(), w.in2, w.env2)
			},
		},
		{
			re: regexp.MustCompile(`^the approval succeeds with 0 repairs, first_tree_green true, 1 request, and review-1.json written$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err1 != nil || w.res1.Record.Verdict != "approve" || w.res1.Repairs != 0 {
					t.Fatalf("approval failed: res=%+v err=%v", w.res1, w.err1)
				}
				if w.res1.Account == nil || !w.res1.Account.Effect.FirstTreeGreen || w.res1.Account.Review.Requests != 1 {
					t.Fatalf("unexpected Account: %+v", w.res1.Account)
				}
				if _, err := os.Stat(filepath.Join(w.env.dir, "review-1.json")); err != nil {
					t.Fatalf("review-1.json missing: %v", err)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the changes run stops with candidate/review_blocked and records the blocker in Account$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				se, ok := sys.AsError(w.err2)
				if !ok || se.Class != "candidate" || se.Reason != "review_blocked" {
					t.Fatalf("expected candidate/review_blocked, got %v", w.err2)
				}
				if w.res2.Account == nil || w.res2.Account.Effect.Blockers != 1 || len(w.res2.Account.Effect.Defects) != 1 {
					t.Fatalf("unexpected blocked Account: %+v", w.res2.Account)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the reviewer edits "([^"]+)" and submits approve, fails verification once, then repairs and approves$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), "broken\n")
				brokenTree, err := w.in.Candidate.Repo.Tree(w.in.Candidate.Start, nil)
				if err != nil {
					t.Fatal(err)
				}
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), "repaired\n")
				repairedTree, err := w.in.Candidate.Repo.Tree(w.in.Candidate.Start, nil)
				if err != nil {
					t.Fatal(err)
				}
				writeText(t, filepath.Join(w.in.Candidate.Root, m[1]), "candidate\n")
				w.env.verifies = []verify.Pass{
					{N: 2, Clean: true, Green: false, Tree: brokenTree, Failing: []string{"unit"}},
					{N: 3, Clean: true, Green: true, Tree: repairedTree},
				}
				w.env.answers = []*provider.Response{
					toolCall("c1", "write_file", `{"path":"`+m[1]+`","content":"broken\n"}`),
					submitCall(`{"verdict":"approve","findings":[]}`),
					toolCall("c2", "write_file", `{"path":"`+m[1]+`","content":"repaired\n"}`),
					submitCall(`{"verdict":"approve","findings":[]}`),
				}
				w.res1, w.err1 = review.Independent{}.Review(context.Background(), w.in, w.env)
				w.checks["repairedTree"] = repairedTree
			},
		},
		{
			re: regexp.MustCompile(`^Env\.Verify runs for both edited trees, approval succeeds with 1 repair, and the final tree matches the verified repair$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				wantTree := w.checks["repairedTree"].(string)
				if len(w.env.requests) < 3 || !strings.Contains(mustJSON(t, w.env.requests[2].Input), "feedback pass 2") {
					t.Fatal("failed verification feedback did not reach the reviewer")
				}
				if w.err1 != nil || w.env.verifyCall != 2 || w.res1.Repairs != 1 || w.res1.Pass.Tree != wantTree {
					t.Fatalf("repair verification failed: err=%v verifyCalls=%d repairs=%d tree=%s want=%s", w.err1, w.env.verifyCall, w.res1.Repairs, w.res1.Pass.Tree, wantTree)
				}
			},
		},
		{
			re: regexp.MustCompile(`^a reviewer uses refresh_verification on an unchanged tree, then after an edit twice$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				writeText(t, filepath.Join(w.in2.Candidate.Root, "app.txt"), "refreshed\n")
				refTree, err := w.in2.Candidate.Repo.Tree(w.in2.Candidate.Start, nil)
				if err != nil {
					t.Fatal(err)
				}
				writeText(t, filepath.Join(w.in2.Candidate.Root, "app.txt"), "candidate\n")
				w.env2.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: refTree, Checks: []verify.CommandResult{{Name: "refresh-marker", Command: "true"}}}}
				w.env2.answers = []*provider.Response{
					toolCall("ref-unchanged", "submit_review", `{"refresh_verification":true}`),
					toolCall("c1", "write_file", `{"path":"app.txt","content":"refreshed\n"}`),
					toolCall("ref-ok", "submit_review", `{"refresh_verification":true}`),
					toolCall("c2", "write_file", `{"path":"app.txt","content":"refreshed2\n"}`),
					toolCall("ref-second", "submit_review", `{"refresh_verification":true}`),
					toolCall("c3", "write_file", `{"path":"app.txt","content":"refreshed\n"}`),
					toolCall("approve-final", "submit_review", `{"verdict":"approve","findings":[]}`),
				}
				w.res2, w.err2 = review.Independent{}.Review(context.Background(), w.in2, w.env2)
			},
		},
		{
			re: regexp.MustCompile(`^unchanged and second refresh_verification calls are refused while the single changed refresh verifies once$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err2 != nil || w.env2.verifyCall != 1 || w.res2.Record.Verdict != "approve" {
					t.Fatalf("refresh_verification run failed: err=%v verifyCalls=%d verdict=%q", w.err2, w.env2.verifyCall, w.res2.Record.Verdict)
				}
				wantAt := []int{0, 0, 0, 1, 1, 1, 1}
				if !slices.Equal(w.env2.verifyAtReq, wantAt) {
					t.Fatalf("unexpected verify call timing: got %v want %v", w.env2.verifyAtReq, wantAt)
				}
				lastReq := mustJSON(t, w.env2.requests[len(w.env2.requests)-1].Input)
				if !strings.Contains(lastReq, "refresh-marker") {
					t.Fatalf("refreshed check results did not reach the reviewer: %s", lastReq)
				}
				outFor := func(callID string) string {
					for _, item := range w.env2.requests[len(w.env2.requests)-1].Input {
						if mm, ok := item.(map[string]any); ok && mm["type"] == "function_call_output" && mm["call_id"] == callID {
							s, _ := mm["output"].(string)
							return s
						}
					}
					return ""
				}
				if strings.Contains(outFor("ref-unchanged"), "refresh-marker") || !strings.Contains(outFor("ref-ok"), "refresh-marker") || strings.Contains(outFor("ref-second"), "refresh-marker") {
					t.Fatalf("unexpected refresh tool outputs: unchanged=%q ok=%q second=%q", outFor("ref-unchanged"), outFor("ref-ok"), outFor("ref-second"))
				}
			},
		},
		{
			re: regexp.MustCompile(`^four invalid verdicts are submitted, when two consecutive prose turns occur, and when three non-consecutive prose turns occur$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				runNew := func(answers ...*provider.Response) (review.Result, error) {
					in, env := makeRepoInput(t, "al", "# Al\n\nSlug: al\nModel: not applicable — al\n", "Feature: Al\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
					env.answers = answers
					return review.Independent{}.Review(context.Background(), in, env)
				}
				bad := submitCall(`{"verdict":"nope","findings":[]}`)
				w.checks["rej_res"], w.checks["rej_err"] = runNew(bad, bad, bad, bad)
				w.checks["consec_res"], w.checks["consec_err"] = runNew(proseResponse("thinking"), proseResponse("still thinking"))
				read := toolCall("r1", "read_file", `{"path":"app.txt"}`)
				w.checks["cap_res"], w.checks["cap_err"] = runNew(proseResponse("p1"), read, proseResponse("p2"), read, proseResponse("p3"), read, proseResponse("p4"))
			},
		},
		{
			re: regexp.MustCompile(`^each run stops with candidate/review_invalid carrying reasons rejected_verdict_exhausted, no_tool_reminder_exhausted, and no_tool_reminder_cap$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for _, tc := range []struct{ key, want string }{
					{"rej", "rejected_verdict_exhausted"},
					{"consec", "no_tool_reminder_exhausted"},
					{"cap", "no_tool_reminder_cap"},
				} {
					res := w.checks[tc.key+"_res"].(review.Result)
					err := w.checks[tc.key+"_err"].(error)
					se, ok := sys.AsError(err)
					if !ok || se.Class != "candidate" || se.Reason != "review_invalid" || res.Invalid == nil || res.Invalid.Reason != tc.want {
						t.Fatalf("%s: got err=%v invalid=%+v want reason %s", tc.key, err, res.Invalid, tc.want)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^Env\.Request refuses the first request with candidate/context_budget_exceeded and succeeds after reset$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				budgetErr := sys.Fail("candidate", "context_budget_exceeded", "too big", 1)
				w.env.reqErrs = []error{nil, budgetErr, nil}
				w.env.answers = []*provider.Response{
					toolCall("r1", "read_file", `{"path":"app.txt"}`),
					submitCall(`{"verdict":"approve","findings":[]}`),
				}
				w.res1, w.err1 = review.Independent{}.Review(context.Background(), w.in, w.env)

				w.env2.reqErrs = []error{nil, budgetErr, budgetErr}
				w.env2.answers = []*provider.Response{
					toolCall("r1", "read_file", `{"path":"app.txt"}`),
				}
				w.res2, w.err2 = review.Independent{}.Review(context.Background(), w.in2, w.env2)
			},
		},
		{
			re: regexp.MustCompile(`^review-1-window-1\.json is archived, a reset handoff is sent, and the review completes cleanly$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err1 != nil || w.res1.Record.Verdict != "approve" {
					t.Fatalf("reset review failed: res=%+v err=%v", w.res1, w.err1)
				}
				winBytes, err := os.ReadFile(filepath.Join(w.env.dir, "review-1-window-1.json"))
				if err != nil || !strings.Contains(string(winBytes), "read_file") {
					t.Fatalf("window archive missing replaced conversation: err=%v", err)
				}
				if len(w.env.requests) < 3 {
					t.Fatalf("expected at least 3 requests, got %d", len(w.env.requests))
				}
				if mustJSON(t, w.env.requests[2].Input[0]) != mustJSON(t, w.env.requests[0].Input[0]) {
					t.Fatalf("reset request did not preserve unchanged opening")
				}
				if !strings.Contains(mustJSON(t, w.env.requests[2].Input), "review-1-window-1.json") {
					t.Fatalf("reset handoff not sent in retry request")
				}
				se, ok := sys.AsError(w.err2)
				if !ok || se.Class != "candidate" || se.Reason != "context_budget_exceeded" {
					t.Fatalf("second consecutive overflow expected candidate/context_budget_exceeded, got %v", w.err2)
				}
				if _, err := os.Stat(filepath.Join(w.env2.dir, "review-1-window-2.json")); !os.IsNotExist(err) {
					t.Fatalf("second consecutive overflow unexpectedly archived review-1-window-2.json")
				}
			},
		},
		{
			re: regexp.MustCompile(`^a native review harness with a blocked StageReviewVerify checkpoint$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Res\n\nSlug: res\nModel: not applicable — res\n"
				w.in, w.env = makeRepoInput(t, "res", intent, "Feature: Res\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				sess := review.Session{
					Role:  w.in.Intent.Role,
					Input: []any{map[string]any{"role": "user", "content": "opening"}},
					Seen:  w.in.Candidate.Tree,
					Tree:  w.in.Candidate.Tree,
					Verdict: &review.Verdict{
						Verdict: "changes",
						Findings: []map[string]any{{
							"path": "app.txt", "line": 1, "severity": "blocking", "message": "original blocker detail",
						}},
					},
				}
				raw, err := sess.Encode()
				if err != nil {
					t.Fatal(err)
				}
				pass := w.in.Evidence.Pass
				w.in.Checkpoint = &review.Checkpoint{Stage: route.StageReviewVerify, Pass: &pass, Base: &pass, Session: raw}
			},
		},
		{
			re: regexp.MustCompile(`^Independent\.Resume runs and the reopened reviewer approves after fresh verification$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				fresh := w.in.Evidence.Pass
				fresh.Checks = []verify.CommandResult{{Name: "resume-marker", Command: "true"}}
				w.env.verifies = []verify.Pass{fresh}
				w.env.answers = []*provider.Response{submitCall(`{"verdict":"approve","findings":[]}`)}
				w.res1, w.err1 = review.Independent{}.Resume(context.Background(), w.in, w.env)
			},
		},
		{
			re: regexp.MustCompile(`^Env\.Verify runs fresh, the original blocking finding is returned, and the review approves$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err1 != nil || w.res1.Record.Verdict != "approve" || w.env.verifyCall != 1 {
					t.Fatalf("resume failed: err=%v verdict=%q verifyCalls=%d", w.err1, w.res1.Record.Verdict, w.env.verifyCall)
				}
				sent := mustJSON(t, w.env.requests[0].Input)
				if !strings.Contains(sent, "opening") {
					t.Fatalf("reopened conversation did not preserve original conversation")
				}
				if !strings.Contains(sent, "resume-marker") {
					t.Fatalf("reopened conversation missing fresh verification evidence")
				}
				if !strings.Contains(sent, "original blocker detail") {
					t.Fatalf("reopened conversation missing original blocker: %s", sent)
				}
			},
		},
		{
			re: regexp.MustCompile(`^Independent\.Resume refuses a nil checkpoint and malformed session JSON with resume_refused$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				inNil := w.in
				inNil.Checkpoint = nil
				_, errNil := review.Independent{}.Resume(context.Background(), inNil, w.env)
				se1, ok1 := sys.AsError(errNil)
				if !ok1 || se1.Reason != "resume_refused" {
					t.Fatalf("nil checkpoint expected resume_refused, got %v", errNil)
				}
				inBad := w.in
				pass := w.in.Evidence.Pass
				inBad.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Session: json.RawMessage(`{bad`)}
				_, errBad := review.Independent{}.Resume(context.Background(), inBad, w.env)
				se2, ok2 := sys.AsError(errBad)
				if !ok2 || se2.Reason != "resume_refused" {
					t.Fatalf("bad session expected resume_refused, got %v", errBad)
				}
			},
		},
		{
			re: regexp.MustCompile(`^an external review harness on a green candidate$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Ext\n\nSlug: ext\nModel: not applicable — ext\n"
				w.in, w.env = makeRepoInput(t, "ext", intent, "Feature: Ext\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				w.in.Candidate.Builder = "builder-session-1"
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^External\.Review runs with a distinct session, then with the builder's session ID, and External\.Resume is called$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				okExec := &specExecutor{t: t, results: []executor.RoundResult{{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)}}}
				w.res1, w.err1 = review.NewExternal(okExec, okExec.Describe(), 4).Review(context.Background(), w.in, w.env)
				w.checks["ok_starts"] = okExec.starts

				in2, env2 := makeRepoInput(t, "ext", w.in.Intent.Text, "Feature: Ext\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				in2.Candidate.Builder = "builder-session-1"
				sameExec := &specExecutor{t: t, sessionIDs: []string{"builder-session-1"}}
				_, w.err2 = review.NewExternal(sameExec, sameExec.Describe(), 4).Review(context.Background(), in2, env2)

				_, resumeErr := review.NewExternal(okExec, okExec.Describe(), 4).Resume(context.Background(), w.in, w.env)
				w.checks["resume_err"] = resumeErr
			},
		},
		{
			re: regexp.MustCompile(`^the distinct session approves with delivered review-1-material\.json custody$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err1 != nil || w.res1.Record.Verdict != "approve" || w.checks["ok_starts"].(int) != 1 {
					t.Fatalf("external approve failed: err=%v verdict=%q starts=%v", w.err1, w.res1.Record.Verdict, w.checks["ok_starts"])
				}
				raw, err := os.ReadFile(filepath.Join(w.env.dir, "executor-review", "review-1-material.json"))
				if err != nil {
					t.Fatal(err)
				}
				var mat review.Material
				if err := json.Unmarshal(raw, &mat); err != nil {
					t.Fatal(err)
				}
				if !mat.Delivered || mat.Session != "ext-session-1" {
					t.Fatalf("unexpected material custody: %+v", mat)
				}
			},
		},
		{
			re: regexp.MustCompile(`^builder session reuse fails with executor protocol error and External\.Resume refuses with resume capability none$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				se, ok := sys.AsError(w.err2)
				if !ok || se.Class != "executor" || se.Reason != executor.ReasonProtocol {
					t.Fatalf("builder session reuse expected executor/protocol, got %v", w.err2)
				}
				re := w.checks["resume_err"].(error)
				if re == nil || !strings.Contains(re.Error(), "resume capability: none") {
					t.Fatalf("External.Resume expected resume capability: none, got %v", re)
				}
			},
		},
		{
			re: regexp.MustCompile(`^an external review harness with a low prompt limit and a large multi-file candidate$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				intent := "# Parts\n\nSlug: pts\nModel: not applicable — pts\n"
				chunkA := strings.Repeat("line-a-payload-0123456789\n", 300)
				chunkB := strings.Repeat("line-b-payload-0123456789\n", 300)
				w.in, w.env = makeRepoInput(t, "pts", intent, "Feature: Pts\n  Scenario: Ok\n    Then ok\n", map[string]string{
					"README.md": "Short README\n",
					"base.txt":  "x\n",
				}, map[string][]byte{
					"a.txt": []byte(chunkA),
					"b.txt": []byte(chunkB),
				}, nil)
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^External\.Review runs over a multi-part candidate and over an oversized mandatory authority$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				limit := 36000
				ex := &specExecutor{
					t:           t,
					promptLimit: limit,
					results: []executor.RoundResult{
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
					},
				}
				w.in.FullContext = true
				w.res1, w.err1 = review.NewExternal(ex, ex.Describe(), 4).Review(context.Background(), w.in, w.env)
				w.checks["parts_starts"] = ex.starts

				inBig, envBig := makeRepoInput(t, "big", "# Big\n\nSlug: big\nModel: not applicable — big\n"+strings.Repeat("authority ", 2400), "Feature: Big\n  Scenario: Ok\n    Then ok\n", map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")}, nil)
				exBig := &specExecutor{t: t, promptLimit: 36000}
				_, w.err2 = review.NewExternal(exBig, exBig.Describe(), 4).Review(context.Background(), inBig, envBig)
				w.checks["big_starts"] = exBig.starts
			},
		},
		{
			re: regexp.MustCompile(`^the multi-part review writes ordered part files and approves across multiple sessions, while oversized authority stops with candidate/context_budget_exceeded before starting any session$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.err1 != nil || w.res1.Record.Verdict != "approve" || w.checks["parts_starts"].(int) < 2 {
					t.Fatalf("multi-part failed: err=%v verdict=%q starts=%d", w.err1, w.res1.Record.Verdict, w.checks["parts_starts"])
				}
				parts, err := filepath.Glob(filepath.Join(w.env.dir, "executor-review", "review-1-part-*.txt"))
				if err != nil {
					t.Fatal(err)
				}
				if len(parts) != w.checks["parts_starts"].(int) || len(parts) < 2 {
					t.Fatalf("expected one session per part: parts=%d starts=%d", len(parts), w.checks["parts_starts"])
				}
				for _, part := range parts {
					if info, err := os.Stat(part); err != nil || info.Size() > 36000 {
						t.Fatalf("part %s is over the prompt limit: %v", part, err)
					}
				}
				se, ok := sys.AsError(w.err2)
				if !ok || se.Class != "candidate" || se.Reason != "context_budget_exceeded" || w.checks["big_starts"].(int) != 0 {
					t.Fatalf("oversized authority expected context_budget_exceeded with 0 starts, got err=%v starts=%d", w.err2, w.checks["big_starts"])
				}
			},
		},
		{
			re: regexp.MustCompile(`^a large generated file matches its configured command versus mismatches its configured command$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				genCmd := "sh gen.sh"
				header := "// Code generated by " + genCmd + " DO NOT EDIT.\n"
				body := header + strings.Repeat("generated-line-0123456789\n", 260)
				script := "#!/bin/sh\nprintf '%s' '" + header + "' > gen.txt\ni=0\nwhile [ $i -lt 260 ]; do printf 'generated-line-0123456789\\n' >> gen.txt; i=$((i+1)); done\n"
				intent := "# Gen\n\nSlug: gen\nModel: not applicable — gen\n"

				inMatch, envMatch := makeRepoInput(t, "gen", intent, "Feature: Gen\n  Scenario: Ok\n    Then ok\n", map[string]string{"gen.sh": script}, map[string][]byte{"gen.txt": []byte(body), "extra.txt": []byte(strings.Repeat("extra-payload-0123456789\n", 260))}, nil)
				inMatch.FullContext = true
				inMatch.Evidence.Commands.Fix = []string{genCmd}
				exMatch := &specExecutor{
					t:           t,
					promptLimit: 36000,
					results: []executor.RoundResult{
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
					},
				}
				w.checks["gen_match_res"], w.checks["gen_match_err"] = review.NewExternal(exMatch, exMatch.Describe(), 4).Review(context.Background(), inMatch, envMatch)
				w.checks["gen_match_dir"] = envMatch.dir
				w.checks["gen_match_sha"] = sha256Hex([]byte(body))

				inMis, envMis := makeRepoInput(t, "gen", intent, "Feature: Gen\n  Scenario: Ok\n    Then ok\n", map[string]string{"gen.sh": script}, map[string][]byte{"gen.txt": []byte(body + "TAMPERED\n"), "extra.txt": []byte(strings.Repeat("extra-payload-0123456789\n", 260))}, nil)
				inMis.FullContext = true
				inMis.Evidence.Commands.Fix = []string{genCmd}
				exMis := &specExecutor{t: t, promptLimit: 36000}
				w.checks["gen_mis_res"], w.checks["gen_mis_err"] = review.NewExternal(exMis, exMis.Describe(), 4).Review(context.Background(), inMis, envMis)
				w.checks["gen_mis_starts"] = exMis.starts
				w.checks["gen_mis_last"] = envMis.last

				unconfMarker := filepath.Join(t.TempDir(), "unconf-ran")
				unconfCmd := "sh unconf.sh"
				unconfHeader := "// Code generated by " + unconfCmd + " DO NOT EDIT.\n"
				unconfBody := unconfHeader + strings.Repeat("generated-line-0123456789\n", 260)
				unconfScript := "#!/bin/sh\necho ran > '" + unconfMarker + "'\n"
				inUnconf, envUnconf := makeRepoInput(t, "gen", intent, "Feature: Gen\n  Scenario: Ok\n    Then ok\n", map[string]string{"unconf.sh": unconfScript}, map[string][]byte{"gen.txt": []byte(unconfBody), "extra.txt": []byte(strings.Repeat("extra-payload-0123456789\n", 260))}, nil)
				inUnconf.FullContext = true
				exUnconf := &specExecutor{
					t:           t,
					promptLimit: 36000,
					results: []executor.RoundResult{
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
						{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)},
					},
				}
				_, w.checks["gen_unconf_err"] = review.NewExternal(exUnconf, exUnconf.Describe(), 4).Review(context.Background(), inUnconf, envUnconf)
				w.checks["gen_unconf_dir"] = envUnconf.dir
				w.checks["gen_unconf_marker"] = unconfMarker
			},
		},
		{
			re: regexp.MustCompile(`^identical regeneration summarizes the file by SHA-256 and mismatched regeneration stops with candidate/review_blocked before any session starts$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if err := w.checks["gen_match_err"]; err != nil {
					t.Fatalf("matching generated review failed: %v", err)
				}
				raw, err := os.ReadFile(filepath.Join(w.checks["gen_match_dir"].(string), "executor-review", "review-1-material.json"))
				if err != nil {
					t.Fatal(err)
				}
				var mat review.Material
				if err := json.Unmarshal(raw, &mat); err != nil {
					t.Fatal(err)
				}
				wantSHA := w.checks["gen_match_sha"].(string)
				if len(mat.Generated) != 1 || mat.Generated[0].Outcome != "summarised" || mat.Generated[0].SHA256 != wantSHA {
					t.Fatalf("expected summarised generated evidence with sha %s, got %+v", wantSHA, mat.Generated)
				}
				matchParts, _ := filepath.Glob(filepath.Join(w.checks["gen_match_dir"].(string), "executor-review", "review-1-part-*.txt"))
				var combined strings.Builder
				for _, p := range matchParts {
					b, _ := os.ReadFile(p)
					combined.Write(b)
				}
				if !strings.Contains(combined.String(), wantSHA) || strings.Contains(combined.String(), "generated-line-0123456789") {
					t.Fatalf("summarised generated file did not replace body with SHA-256")
				}
				misErr := w.checks["gen_mis_err"].(error)
				se, ok := sys.AsError(misErr)
				last, _ := w.checks["gen_mis_last"].(*core.ReviewRecord)
				if !ok || se.Class != "candidate" || se.Reason != "review_blocked" || w.checks["gen_mis_starts"].(int) != 0 || last == nil || len(last.Findings) == 0 || last.Findings[0]["path"] != "gen.txt" {
					t.Fatalf("mismatch expected candidate/review_blocked finding on gen.txt with 0 starts, got err=%v starts=%d last=%+v", misErr, w.checks["gen_mis_starts"], last)
				}
				if err := w.checks["gen_unconf_err"]; err != nil {
					t.Fatalf("unconfigured generated command review failed: %v", err)
				}
				if _, err := os.Stat(w.checks["gen_unconf_marker"].(string)); !os.IsNotExist(err) {
					t.Fatalf("unconfigured generator command unexpectedly executed")
				}
				rawU, err := os.ReadFile(filepath.Join(w.checks["gen_unconf_dir"].(string), "executor-review", "review-1-material.json"))
				if err != nil {
					t.Fatal(err)
				}
				var matU review.Material
				if err := json.Unmarshal(rawU, &matU); err != nil {
					t.Fatal(err)
				}
				if len(matU.Generated) != 1 || matU.Generated[0].Outcome != "kept" {
					t.Fatalf("unconfigured generator expected outcome kept, got %+v", matU.Generated)
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-review binary$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_REVIEW_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.checks = map[string]any{}
			},
		},
		{
			re: regexp.MustCompile(`^invoked with missing required flags, extra positional arg, parent-traversal slug, symlinked outside intent, missing intent beside a present acceptance feature, missing acceptance feature, invalid project\.yaml, and unknown start commit$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				runGit(t, root, "init", "-q", "-b", "main")
				writeText(t, filepath.Join(root, "a.txt"), "a\n")
				runGit(t, root, "add", "-A")
				runGit(t, root, "commit", "-q", "-m", "init")
				head := runGit(t, root, "rev-parse", "HEAD")

				outsideIntent := filepath.Join(t.TempDir(), "outside.md")
				writeText(t, outsideIntent, "# Out\n\nSlug: sym\nModel: not applicable — x\n")
				if err := os.MkdirAll(filepath.Join(root, ".kogen/intents/sym"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outsideIntent, filepath.Join(root, ".kogen/intents/sym/intent.md")); err != nil {
					t.Fatal(err)
				}
				writeText(t, filepath.Join(root, ".kogen/intents/sym/acceptance.feature"), "Feature: Sym\n")

				writeText(t, filepath.Join(root, ".kogen/intents/nointent/acceptance.feature"), "Feature: NoIntent\n")

				writeText(t, filepath.Join(root, ".kogen/intents/nofeat/intent.md"), "# NoFeat\n\nSlug: nofeat\nModel: not applicable — x\n")

				rootBadCfg, _ := filepath.EvalSymlinks(t.TempDir())
				runGit(t, rootBadCfg, "init", "-q", "-b", "main")
				writeText(t, filepath.Join(rootBadCfg, ".kogen/intents/cfg/intent.md"), "# Cfg\n\nSlug: cfg\nModel: not applicable — x\n")
				writeText(t, filepath.Join(rootBadCfg, ".kogen/intents/cfg/acceptance.feature"), "Feature: Cfg\n")
				writeText(t, filepath.Join(rootBadCfg, ".kogen/project.yaml"), "version: invalid\n")
				runGit(t, rootBadCfg, "add", "-A")
				runGit(t, rootBadCfg, "commit", "-q", "-m", "init")
				badHead := runGit(t, rootBadCfg, "rev-parse", "HEAD")

				writeText(t, filepath.Join(root, ".kogen/evil/intent.md"), "# Evil\n\nSlug: ../evil\nModel: not applicable — x\n")
				writeText(t, filepath.Join(root, ".kogen/evil/acceptance.feature"), "Feature: Evil\n")

				writeText(t, filepath.Join(root, ".kogen/intents/ok/intent.md"), "# Ok\n\nSlug: ok\nModel: not applicable — x\n")
				writeText(t, filepath.Join(root, ".kogen/intents/ok/acceptance.feature"), "Feature: Ok\n")
				writeText(t, filepath.Join(root, ".kogen/project.yaml"), "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: ok\n      run: 'true'\n")

				type cliCase struct {
					name       string
					args       []string
					wantPrefix string
				}
				cases := []cliCase{
					{"missing_start", []string{"-root", root, "-slug", "ok", "-model", "m"}, "usage: kogen-review "},
					{"missing_slug", []string{"-root", root, "-start", head, "-model", "m"}, "usage: kogen-review "},
					{"missing_model", []string{"-root", root, "-start", head, "-slug", "ok"}, "usage: kogen-review "},
					{"extra_arg", []string{"-root", root, "-start", head, "-slug", "ok", "-model", "m", "extra"}, "usage: kogen-review "},
					{"traversal_slug", []string{"-root", root, "-start", head, "-slug", "../evil", "-model", "m"}, "kogen-review: "},
					{"symlink_intent", []string{"-root", root, "-start", head, "-slug", "sym", "-model", "m"}, "kogen-review: "},
					{"missing_intent", []string{"-root", root, "-start", head, "-slug", "nointent", "-model", "m"}, "kogen-review: "},
					{"missing_feature", []string{"-root", root, "-start", head, "-slug", "nofeat", "-model", "m"}, "kogen-review: "},
					{"bad_project_yaml", []string{"-root", rootBadCfg, "-start", badHead, "-slug", "cfg", "-model", "m"}, "kogen-review: "},
					{"tree_start", []string{"-root", root, "-start", runGit(t, root, "rev-parse", head+"^{tree}"), "-slug", "ok", "-model", "m"}, "kogen-review: "},
					{"unknown_start", []string{"-root", root, "-start", "no-such-rev", "-slug", "ok", "-model", "m"}, "kogen-review: "},
				}
				for _, tc := range cases {
					tmp := t.TempDir()
					code, stdout, stderr := runCLI(t, w.bin, []string{"TMPDIR=" + tmp}, tc.args...)
					entries, _ := os.ReadDir(tmp)
					w.checks[tc.name] = []any{code, stdout, stderr, tc.wantPrefix, len(entries)}
				}
			},
		},
		{
			re: regexp.MustCompile(`^every invocation exits 2 with empty stdout, usage or kogen-review error on stderr, and creates no temporary run folder$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				for name, raw := range w.checks {
					r := raw.([]any)
					code, stdout, stderr, wantPrefix, left := r[0].(int), r[1].(string), r[2].(string), r[3].(string), r[4].(int)
					singleLine := strings.Count(strings.TrimSuffix(stderr, "\n"), "\n") == 0
					if code != 2 || stdout != "" || !strings.HasPrefix(stderr, wantPrefix) || !singleLine || left != 0 {
						t.Fatalf("%s: code=%d stdout=%q stderr=%q left=%d", name, code, stdout, stderr, left)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^the compiled kogen-review binary and a loopback provider$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if specBinaryPath == "" {
					t.Fatal("KOGEN_REVIEW_SPEC_BIN is not set")
				}
				w.bin = specBinaryPath
				w.checks = map[string]any{}
				newLoopbackChatGPT(t, w)
			},
		},
		{
			re: regexp.MustCompile(`^invoked on checkouts with no checks and with a failing check$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				makeCheckout := func(cfgYAML string) (string, string) {
					root, _ := filepath.EvalSymlinks(t.TempDir())
					runGit(t, root, "init", "-q", "-b", "main")
					writeText(t, filepath.Join(root, ".kogen/intents/tiny/intent.md"), "# Tiny\n\nSlug: tiny\nModel: not applicable — tiny\nAcceptance:\n- .kogen/intents/tiny/acceptance.feature\n")
					writeText(t, filepath.Join(root, ".kogen/intents/tiny/acceptance.feature"), "Feature: Tiny\n")
					writeText(t, filepath.Join(root, ".kogen/project.yaml"), cfgYAML)
					runGit(t, root, "add", "-A")
					runGit(t, root, "commit", "-q", "-m", "start")
					return root, runGit(t, root, "rev-parse", "HEAD")
				}
				home := t.TempDir()
				creds := filepath.Join(home, ".kogen", "credentials")
				if err := os.MkdirAll(creds, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filepath.Join(home, ".kogen"), 0o700); err != nil {
					t.Fatal(err)
				}
				login, _ := json.Marshal(map[string]any{
					"access_token": "fake-access-token", "refresh_token": "fake-refresh-token", "client_id": "oaiapp_fake",
					"expires_at": time.Now().Add(24 * time.Hour).Unix(), "scope": "openid", "email": "spec@example.invalid",
				})
				writeFileMode(t, filepath.Join(creds, "chatgpt.json"), login, 0o600)
				var wg sync.WaitGroup
				var c1, c2 int
				var o1, o2 string
				wg.Add(2)
				go func() {
					defer wg.Done()
					r1, h1 := makeCheckout("version: 1\ncommands:\n  setup: []\n  fix: []\n  checks: []\n")
					c1, o1, _ = runCLI(t, w.bin, []string{"HOME=" + home, "TMPDIR=" + t.TempDir(), "KOGEN_PROVIDER_URL=" + w.srv.URL}, "-root", r1, "-start", h1, "-slug", "tiny", "-model", "m")
				}()
				go func() {
					defer wg.Done()
					r2, h2 := makeCheckout("version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: fail\n      run: 'false'\n")
					c2, o2, _ = runCLI(t, w.bin, []string{"HOME=" + home, "TMPDIR=" + t.TempDir(), "KOGEN_PROVIDER_URL=" + w.srv.URL}, "-root", r2, "-start", h2, "-slug", "tiny", "-model", "m")
				}()
				wg.Wait()
				w.checks["nochecks"] = []any{c1, o1}
				w.checks["failed"] = []any{c2, o2}
			},
		},
		{
			re: regexp.MustCompile(`^both exit 1 with verification error JSON, initial-verification\.json states no_checks and failed, and zero provider requests$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				if w.srvHits.Load() != 0 {
					t.Fatalf("expected 0 provider requests before initial verification passes, got %d", w.srvHits.Load())
				}
				for _, tc := range []struct{ key, wantState string }{{"nochecks", "no_checks"}, {"failed", "failed"}} {
					r := w.checks[tc.key].([]any)
					outStr := r[1].(string)
					if r[0].(int) != 1 || strings.Count(strings.TrimSuffix(outStr, "\n"), "\n") != 0 {
						t.Fatalf("%s: exit=%d out=%q", tc.key, r[0], outStr)
					}
					var env struct {
						Verdict string `json:"verdict"`
						Run     string `json:"run"`
						Error   *struct {
							Class  string `json:"class"`
							Reason string `json:"reason"`
						} `json:"error"`
					}
					if err := json.Unmarshal([]byte(r[1].(string)), &env); err != nil {
						t.Fatalf("%s JSON: %v (%s)", tc.key, err, r[1])
					}
					if env.Verdict != "error" || env.Error == nil || env.Error.Class != "verification" || env.Error.Reason != tc.wantState {
						t.Fatalf("%s envelope: %+v", tc.key, env)
					}
					raw, err := os.ReadFile(filepath.Join(env.Run, "initial-verification.json"))
					if err != nil {
						t.Fatal(err)
					}
					var rec struct {
						State string `json:"state"`
					}
					if err := json.Unmarshal(raw, &rec); err != nil || rec.State != tc.wantState {
						t.Fatalf("%s initial-verification.json: %s", tc.key, raw)
					}
				}
			},
		},
		{
			re: regexp.MustCompile(`^invoked on a passing checkout where the reviewer approves unchanged versus edits a file before approving$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				home := t.TempDir()
				creds := filepath.Join(home, ".kogen", "credentials")
				if err := os.MkdirAll(creds, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(filepath.Join(home, ".kogen"), 0o700); err != nil {
					t.Fatal(err)
				}
				login, _ := json.Marshal(map[string]any{
					"access_token": "fake-access-token", "refresh_token": "fake-refresh-token", "client_id": "oaiapp_fake",
					"expires_at": time.Now().Add(24 * time.Hour).Unix(), "scope": "openid", "email": "spec@example.invalid",
				})
				writeFileMode(t, filepath.Join(creds, "chatgpt.json"), login, 0o600)

				makePassing := func() (string, string) {
					root, _ := filepath.EvalSymlinks(t.TempDir())
					runGit(t, root, "init", "-q", "-b", "main")
					writeText(t, filepath.Join(root, "app.txt"), "base\n")
					writeText(t, filepath.Join(root, ".kogen/intents/tiny/intent.md"), "# Tiny\n\nSlug: tiny\nModel: not applicable — tiny\nAcceptance:\n- .kogen/intents/tiny/acceptance.feature\n")
					writeText(t, filepath.Join(root, ".kogen/intents/tiny/acceptance.feature"), "Feature: Tiny\n")
					writeText(t, filepath.Join(root, ".kogen/project.yaml"), "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: ok\n      run: 'true'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n")
					runGit(t, root, "add", "-A")
					runGit(t, root, "commit", "-q", "-m", "start")
					start := runGit(t, root, "rev-parse", "HEAD")
					writeText(t, filepath.Join(root, "app.txt"), "candidate\n")
					return root, start
				}

				startScriptServer := func(handlers ...http.HandlerFunc) *httptest.Server {
					var mu sync.Mutex
					idx := 0
					s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
						_, _ = io.ReadAll(req.Body)
						mu.Lock()
						var h http.HandlerFunc
						if idx < len(handlers) {
							h = handlers[idx]
							idx++
						}
						mu.Unlock()
						if h == nil {
							rw.WriteHeader(http.StatusBadRequest)
							return
						}
						h(rw, req)
					}))
					t.Cleanup(s.Close)
					return s
				}
				s1 := startScriptServer(
					sseHandler(map[string]any{"type": "function_call", "call_id": "s1", "name": "submit_review", "arguments": `{"verdict":"approve","findings":[]}`}),
				)
				s2 := startScriptServer(
					sseHandler(map[string]any{"type": "function_call", "call_id": "w1", "name": "write_file", "arguments": `{"path":"app.txt","content":"edited\n"}`}),
					sseHandler(map[string]any{"type": "function_call", "call_id": "s2", "name": "submit_review", "arguments": `{"verdict":"approve","findings":[]}`}),
				)

				var wg sync.WaitGroup
				var c1, c2 int
				var o1, e1, o2, e2 string
				wg.Add(2)
				go func() {
					defer wg.Done()
					r1, h1 := makePassing()
					c1, o1, e1 = runCLI(t, w.bin, []string{"HOME=" + home, "TMPDIR=" + t.TempDir(), "KOGEN_PROVIDER_URL=" + s1.URL}, "-root", r1, "-start", h1, "-slug", "tiny", "-model", "m")
				}()
				go func() {
					defer wg.Done()
					r2, h2 := makePassing()
					c2, o2, e2 = runCLI(t, w.bin, []string{"HOME=" + home, "TMPDIR=" + t.TempDir(), "KOGEN_PROVIDER_URL=" + s2.URL}, "-root", r2, "-start", h2, "-slug", "tiny", "-model", "m")
				}()
				wg.Wait()
				w.checks["cli_ok"] = []any{c1, o1, e1}
				w.checks["cli_edit"] = []any{c2, o2, e2}
			},
		},
		{
			re: regexp.MustCompile(`^unchanged approval exits 0 with verdict approve and edited approval exits 1 with review/repair_unverified and submitted metadata retained$`),
			fn: func(t *testing.T, w *reviewWorld, st gherkinStep, m []string) {
				okRun := w.checks["cli_ok"].([]any)
				if okRun[0].(int) != 0 || strings.Count(strings.TrimSuffix(okRun[1].(string), "\n"), "\n") != 0 {
					t.Fatalf("unchanged CLI approval exited %d: out=%s err=%s", okRun[0], okRun[1], okRun[2])
				}
				var out1 struct {
					Verdict string `json:"verdict"`
					Run     string `json:"run"`
				}
				if err := json.Unmarshal([]byte(okRun[1].(string)), &out1); err != nil || out1.Verdict != "approve" {
					t.Fatalf("unchanged CLI output: %s", okRun[1])
				}
				if _, err := os.Stat(filepath.Join(out1.Run, "initial-verification.json")); err != nil {
					t.Fatalf("missing initial-verification.json on passing run: %v", err)
				}

				editRun := w.checks["cli_edit"].([]any)
				if editRun[0].(int) != 1 || strings.Count(strings.TrimSuffix(editRun[1].(string), "\n"), "\n") != 0 {
					t.Fatalf("edited CLI approval exited %d: out=%s err=%s", editRun[0], editRun[1], editRun[2])
				}
				var out2 struct {
					Verdict string `json:"verdict"`
					Error   *struct {
						Class  string `json:"class"`
						Reason string `json:"reason"`
					} `json:"error"`
					Submitted *struct {
						Verdict string `json:"verdict"`
					} `json:"submitted"`
				}
				if err := json.Unmarshal([]byte(editRun[1].(string)), &out2); err != nil {
					t.Fatalf("edited CLI JSON: %v (%s)", err, editRun[1])
				}
				if out2.Verdict != "error" || out2.Error == nil || out2.Error.Class != "review" || out2.Error.Reason != "repair_unverified" || out2.Submitted == nil || out2.Submitted.Verdict != "approve" {
					t.Fatalf("unexpected edited CLI output: %+v", out2)
				}
			},
		},
	}...)
}

func verifyProseTags(t *testing.T, scenarios []gherkinScenario) {
	t.Helper()
	tagRe := regexp.MustCompile(`@[A-Z]+-[0-9]+`)
	proseTags := map[string]bool{}
	entries, err := os.ReadDir("prose")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join("prose", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range tagRe.FindAllString(string(b), -1) {
			proseTags[tag] = true
		}
	}
	featTags := map[string]bool{}
	for _, sc := range scenarios {
		for _, tag := range sc.tags {
			featTags[tag] = true
		}
	}
	for tag := range proseTags {
		if !featTags[tag] {
			t.Errorf("prose tag %s has no scenario", tag)
		}
	}
	for tag := range featTags {
		if !proseTags[tag] {
			t.Errorf("scenario tag %s has no prose section", tag)
		}
	}
}

func TestLivingSpec(t *testing.T) {
	scenarios, err := loadAllFeatures("features")
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 23 {
		t.Fatalf("expected 23 living spec scenarios, got %d", len(scenarios))
	}
	verifyProseTags(t, scenarios)
	bindings := makeBindings()
	hit := make([]atomic.Bool, len(bindings))
	t.Run("scenarios", func(t *testing.T) {
		for _, sc := range scenarios {
			sc := sc
			t.Run(sc.file+"/"+sc.name, func(t *testing.T) {
				t.Parallel()
				w := &reviewWorld{}
				runScenarioSteps(t, sc, w, bindings, hit)
			})
		}
	})
	for i := range bindings {
		if !hit[i].Load() {
			t.Errorf("unused step binding %d: %s", i, bindings[i].re.String())
		}
	}
}
