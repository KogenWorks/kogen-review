package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func setupRerunRepo(t *testing.T, configYAML string, mutateCandidate func(root string)) (string, string) {
	t.Helper()
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = root
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
		return string(bytes.TrimSpace(b))
	}
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("config", "user.email", "test@example.invalid")
	git("config", "user.name", "Test")
	write(".kogen/intents/tiny/intent.md", "# Tiny\n\nSlug: tiny\nModel: not applicable — simple\nAcceptance:\n- .kogen/intents/tiny/acceptance.feature\n")
	write(".kogen/intents/tiny/acceptance.feature", "Feature: Tiny\n")
	write(".kogen/project.yaml", configYAML)
	git("add", "-A")
	git("commit", "-qm", "base")
	start := git("rev-parse", "HEAD")
	if mutateCandidate != nil {
		mutateCandidate(root)
	}
	return root, start
}

func runWithCountingProvider(t *testing.T, root, start string) (int, result, map[string]any, int32, map[string]any) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"code":"refused_by_fake","type":"invalid_request_error","message":"refused"}}`)
	}))
	defer srv.Close()

	home := t.TempDir()
	t.Setenv("HOME", home)
	creds := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	login, _ := json.Marshal(map[string]any{
		"access_token": "fake-access", "refresh_token": "fake-refresh", "client_id": "oaiapp_fakeclient",
		"expires_at": time.Now().Add(24 * time.Hour).Unix(),
	})
	if err := os.WriteFile(filepath.Join(creds, "chatgpt.json"), login, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KOGEN_PROVIDER_URL", srv.URL)
	t.Setenv("TMPDIR", t.TempDir())

	var out, stderr bytes.Buffer
	code := run([]string{
		"-root", root,
		"-start", start,
		"-slug", "tiny",
		"-provider", "chatgpt",
		"-model", "test-model",
	}, &out, &stderr)
	var res result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal stdout: %v; stdout=%q stderr=%q", err, out.String(), stderr.String())
	}
	var stdoutMap map[string]any
	if err := json.Unmarshal(out.Bytes(), &stdoutMap); err != nil {
		t.Fatalf("unmarshal stdout map: %v; stdout=%q", err, out.String())
	}
	t.Cleanup(func() {
		if res.Run != "" {
			_ = os.RemoveAll(res.Run)
		}
	})
	b, err := os.ReadFile(filepath.Join(res.Run, "initial-verification.json"))
	if err != nil {
		t.Fatalf("read initial-verification.json: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(b, &record); err != nil {
		t.Fatalf("unmarshal initial-verification.json: %v", err)
	}
	return code, res, stdoutMap, hits.Load(), record
}

func assertNoRerunFields(t *testing.T, stdoutMap, record map[string]any) {
	t.Helper()
	for _, key := range []string{"unreliable_checks", "check_reruns"} {
		if _, ok := stdoutMap[key]; ok {
			t.Fatalf("stdout JSON unexpectedly contains %q: %v", key, stdoutMap)
		}
		if _, ok := record[key]; ok {
			t.Fatalf("initial-verification.json unexpectedly contains %q: %v", key, record)
		}
	}
}

func countLines(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	trimmed := strings.TrimSpace(string(b))
	if trimmed == "" {
		return 0
	}
	return len(strings.Split(trimmed, "\n"))
}

func TestFailingCheckBlocksReview(t *testing.T) {
	t.Run("fails on candidate and base", func(t *testing.T) {
		stateDir := t.TempDir()
		runsFile := filepath.Join(stateDir, "runs.log")
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: base-red\n      run: 'echo run >> " + runsFile + "; echo base-red-output; exit 3'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, nil)

		code, res, stdoutMap, hits, record := runWithCountingProvider(t, root, start)
		if code != 1 {
			t.Fatalf("got exit code %d, want 1", code)
		}
		if hits != 0 {
			t.Fatalf("got %d provider requests, want 0", hits)
		}
		if res.Verdict != "error" {
			t.Fatalf("got verdict %q, want %q", res.Verdict, "error")
		}
		if res.Error == nil || res.Error.Class != "verification" || res.Error.Reason != "failed" {
			t.Fatalf("got error %+v, want verification/failed", res.Error)
		}
		if !strings.Contains(res.Error.Detail, "base-red") || !strings.Contains(res.Error.Detail, "base-red-output") {
			t.Fatalf("got detail %q, want check name and output", res.Error.Detail)
		}
		if got := countLines(t, runsFile); got != 1 {
			t.Fatalf("got %d check runs, want 1", got)
		}
		if record["state"] != "failed" {
			t.Fatalf("got state %v, want failed", record["state"])
		}
		assertNoRerunFields(t, stdoutMap, record)
	})

	t.Run("fails once and would pass on second run", func(t *testing.T) {
		stateDir := t.TempDir()
		runsFile := filepath.Join(stateDir, "runs.log")
		flakyFile := filepath.Join(stateDir, "flaky.count")
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: flaky\n      run: 'echo run >> " + runsFile + "; if [ ! -f " + flakyFile + " ]; then echo first > " + flakyFile + "; echo flaky-fail; exit 1; fi; echo flaky-pass'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, nil)

		code, res, stdoutMap, hits, record := runWithCountingProvider(t, root, start)
		if code != 1 {
			t.Fatalf("got exit code %d, want 1", code)
		}
		if hits != 0 {
			t.Fatalf("got %d provider requests, want 0", hits)
		}
		if res.Verdict != "error" {
			t.Fatalf("got verdict %q, want %q", res.Verdict, "error")
		}
		if res.Error == nil || res.Error.Class != "verification" || res.Error.Reason != "failed" {
			t.Fatalf("got error %+v, want verification/failed", res.Error)
		}
		if !strings.Contains(res.Error.Detail, "flaky") || !strings.Contains(res.Error.Detail, "flaky-fail") {
			t.Fatalf("got detail %q, want check name and output", res.Error.Detail)
		}
		if got := countLines(t, runsFile); got != 1 {
			t.Fatalf("got %d check runs, want 1", got)
		}
		if record["state"] != "failed" {
			t.Fatalf("got state %v, want failed", record["state"])
		}
		assertNoRerunFields(t, stdoutMap, record)
	})

	t.Run("all checks pass", func(t *testing.T) {
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: ok\n      run: 'echo ok'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, nil)

		_, _, stdoutMap, hits, record := runWithCountingProvider(t, root, start)
		if hits == 0 {
			t.Fatalf("got 0 provider requests, want > 0 when all checks pass; record=%v", record)
		}
		if record["state"] != "passed" {
			t.Fatalf("got state %v, want passed", record["state"])
		}
		assertNoRerunFields(t, stdoutMap, record)
	})
}
