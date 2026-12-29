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

func runWithCountingProvider(t *testing.T, root, start string) (int, result, int32, map[string]any) {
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
	t.Setenv("TMPDIR", t.TempDir())

	var out, stderr bytes.Buffer
	code := run([]string{
		"-root", root,
		"-start", start,
		"-slug", "tiny",
		"-provider", "openai-compatible",
		"-model", "test-model",
		"-base-url", srv.URL + "/v1",
	}, &out, &stderr)
	var res result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal stdout: %v; stdout=%q stderr=%q", err, out.String(), stderr.String())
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
	return code, res, hits.Load(), record
}

func TestUnreliableCheckRerun(t *testing.T) {
	t.Run("passes on candidate rerun and runs remaining checks", func(t *testing.T) {
		stateDir := t.TempDir()
		flakyFile := filepath.Join(stateDir, "flaky.count")
		laterFile := filepath.Join(stateDir, "later.ran")
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: flaky\n      run: 'if [ ! -f " + flakyFile + " ]; then echo first > " + flakyFile + "; echo flaky-fail; exit 1; fi; echo flaky-pass'\n    - name: later\n      run: 'echo ran > " + laterFile + "'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, nil)

		_, res, hits, record := runWithCountingProvider(t, root, start)
		if hits == 0 {
			t.Fatalf("got 0 provider requests, want > 0 when flaky check passed on rerun; record=%v", record)
		}
		if record["state"] != "passed" {
			t.Fatalf("got state %v, want passed", record["state"])
		}
		if len(res.UnreliableChecks) != 1 {
			t.Fatalf("got %d unreliable checks, want 1: %+v", len(res.UnreliableChecks), res.UnreliableChecks)
		}
		u := res.UnreliableChecks[0]
		if u.Name != "flaky" || u.Reason != "passed_on_candidate_rerun" {
			t.Fatalf("got unreliable check %+v, want name=flaky reason=passed_on_candidate_rerun", u)
		}
		if u.Initial.Status == 0 || u.Candidate.Status != 0 {
			t.Fatalf("got initial=%d candidate=%d, want initial!=0 candidate==0", u.Initial.Status, u.Candidate.Status)
		}
		if _, err := os.Stat(laterFile); err != nil {
			t.Fatalf("expected later check to run, got error: %v", err)
		}
		if _, ok := record["unreliable_checks"]; !ok {
			t.Fatalf("initial-verification.json missing unreliable_checks: %v", record)
		}
	})

	t.Run("fails on both candidate and base", func(t *testing.T) {
		stateDir := t.TempDir()
		laterFile := filepath.Join(stateDir, "later.ran")
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: base-red\n      run: 'echo base-red-output; exit 3'\n    - name: later\n      run: 'echo ran > " + laterFile + "'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, nil)

		_, res, hits, record := runWithCountingProvider(t, root, start)
		if hits == 0 {
			t.Fatalf("got 0 provider requests, want > 0 when check also fails on base; record=%v", record)
		}
		if record["state"] != "passed" {
			t.Fatalf("got state %v, want passed", record["state"])
		}
		if len(res.UnreliableChecks) != 1 {
			t.Fatalf("got %d unreliable checks, want 1: %+v", len(res.UnreliableChecks), res.UnreliableChecks)
		}
		u := res.UnreliableChecks[0]
		if u.Name != "base-red" || u.Reason != "failed_on_base" {
			t.Fatalf("got unreliable check %+v, want name=base-red reason=failed_on_base", u)
		}
		if u.Candidate.Status != 3 || u.Base.Status != 3 {
			t.Fatalf("got candidate=%d base=%d, want 3 and 3", u.Candidate.Status, u.Base.Status)
		}
		if _, err := os.Stat(laterFile); err != nil {
			t.Fatalf("expected later check to run, got error: %v", err)
		}
	})

	t.Run("fails on candidate rerun and passes on base still blocks", func(t *testing.T) {
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: regression\n      run: 'test ! -f broken.txt'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "broken.txt"), []byte("broken\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		})

		code, res, hits, record := runWithCountingProvider(t, root, start)
		if code == 0 {
			t.Fatalf("got exit 0, want nonzero for real regression")
		}
		if hits != 0 {
			t.Fatalf("got %d provider requests, want 0", hits)
		}
		if res.Error == nil || res.Error.Class != "verification" || res.Error.Reason != "failed" {
			t.Fatalf("got error %+v, want verification/failed", res.Error)
		}
		if len(res.UnreliableChecks) != 0 {
			t.Fatalf("got unreliable checks %+v, want none", res.UnreliableChecks)
		}
		if record["state"] != "failed" {
			t.Fatalf("got state %v, want failed", record["state"])
		}
		if _, ok := record["check_reruns"]; !ok {
			t.Fatalf("initial-verification.json missing check_reruns: %v", record)
		}
	})

	t.Run("flaky check does not hide later real regression", func(t *testing.T) {
		stateDir := t.TempDir()
		flakyFile := filepath.Join(stateDir, "flaky.count")
		cfg := "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: flaky\n      run: 'if [ ! -f " + flakyFile + " ]; then echo first > " + flakyFile + "; exit 1; fi'\n    - name: regression\n      run: 'test ! -f broken.txt'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n"
		root, start := setupRerunRepo(t, cfg, func(root string) {
			if err := os.WriteFile(filepath.Join(root, "broken.txt"), []byte("broken\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		})

		code, res, hits, record := runWithCountingProvider(t, root, start)
		if code == 0 || hits != 0 {
			t.Fatalf("got code=%d hits=%d, want nonzero and 0", code, hits)
		}
		if record["state"] != "failed" {
			t.Fatalf("got state %v, want failed", record["state"])
		}
		if len(res.UnreliableChecks) != 1 || res.UnreliableChecks[0].Name != "flaky" {
			t.Fatalf("got unreliable checks %+v, want only flaky", res.UnreliableChecks)
		}
		passMap, _ := record["pass"].(map[string]any)
		failing, _ := passMap["failing"].([]any)
		if len(failing) != 1 || failing[0] != "regression" {
			t.Fatalf("got failing=%v, want [regression]", failing)
		}
	})
}
