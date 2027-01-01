package contract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

// The maintained Quint model of Review's approval guarantees and its required-path inventory.
const (
	quintModel     = "testdata/quint/review_replay.qnt"
	quintInventory = "testdata/quint/paths.json"
)

// quint runs the Quint tool resolved in TestMain and returns its stdout.
func quint(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(quintNode, append([]string{quintTool}, args...)...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("quint %s: %v\n%s", strings.Join(args, " "), err, ee.Stderr)
		}
		t.Fatalf("quint %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}

func quintSHA(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// quintReplayAction runs the real review.Independent.Review for one model path: greenApproval
// approves the green pass untouched, changedApproval approves after the candidate tree changed
// (one repair, verified by the caller).
func quintReplayAction(t *testing.T, action string) (repairs int, verdict string) {
	t.Helper()
	in, h := newReview(t)
	h.answers = []*provider.Response{submitReview(`{"verdict":"approve","findings":[]}`)}
	switch action {
	case "greenApproval":
	case "changedApproval":
		writeFile(t, filepath.Join(in.Candidate.Root, "app.txt"), otherText)
		h.answers = append(h.answers, submitReview(`{"verdict":"approve","findings":[]}`))
		h.verifies = []verify.Pass{{N: 2, Clean: true, Green: true, Tree: otherTree}}
	default:
		t.Fatalf("the model's path %q has no replay against review.Independent.Review", action)
	}
	res, err := review.Independent{}.Review(context.Background(), in, h)
	if err != nil {
		t.Fatalf("%s: review failed: %v", action, err)
	}
	return res.Repairs, res.Record.Verdict
}

// TestQuintReplay generates a real Quint trace of the maintained model, replays every transition
// against review.Independent.Review and fails on a result that differs from the model or a
// required path the trace did not execute. On a pass it retains the trace and an evidence record
// (model digest, trace digest, tool version, required and executed paths) in t.ArtifactDir.
func TestQuintReplay(t *testing.T) {
	if quintNode == "" || quintTool == "" {
		t.Fatal("the Quint tool is unavailable: the caller must set KOGEN_NODE and KOGEN_QUINT, or have an installed kogen on PATH")
	}
	modelBytes, err := os.ReadFile(quintModel)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(quintInventory)
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(raw, &inventory); err != nil {
		t.Fatalf("%s: %v", quintInventory, err)
	}

	tracePath := filepath.Join(t.TempDir(), "trace.itf.json")
	quint(t, "run", quintModel, "--init=init", "--step=step", "--mbt", "--max-steps=2",
		"--max-samples=1", "--seed=1", "--backend=typescript", "--out-itf="+tracePath)
	traceBytes, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	var trace struct {
		States []struct {
			Action  string `json:"mbt::actionTaken"`
			Repairs struct {
				Big string `json:"#bigint"`
			} `json:"repairs"`
			Verdict string `json:"verdict"`
		} `json:"states"`
	}
	if err := json.Unmarshal(traceBytes, &trace); err != nil {
		t.Fatalf("trace.itf.json: %v", err)
	}

	declared := map[string]bool{}
	for _, p := range inventory.Required {
		declared[p] = true
	}
	ran := map[string]bool{}
	executed := []string{}
	for i, s := range trace.States {
		if i == 0 {
			continue // the initial state is not a transition
		}
		want, err := strconv.Atoi(s.Repairs.Big)
		if err != nil {
			t.Fatalf("state %d: repairs %q: %v", i, s.Repairs.Big, err)
		}
		if !declared[s.Action] {
			t.Errorf("the trace executed path %q, which the inventory does not declare", s.Action)
		}
		repairs, verdict := quintReplayAction(t, s.Action)
		if repairs != want || verdict != s.Verdict {
			t.Errorf("%s: review gave repairs %d, verdict %q; the model expects repairs %d, verdict %q",
				s.Action, repairs, verdict, want, s.Verdict)
		}
		ran[s.Action] = true
		executed = append(executed, s.Action)
	}
	for _, p := range inventory.Required {
		if !ran[p] {
			t.Errorf("required path %s was not executed by the trace", p)
		}
	}

	dir := t.ArtifactDir()
	if err := os.WriteFile(filepath.Join(dir, "trace.itf.json"), traceBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	evidence, err := json.Marshal(struct {
		ModelSHA256 string   `json:"model_sha256"`
		TraceSHA256 string   `json:"trace_sha256"`
		ToolVersion string   `json:"tool_version"`
		Required    []string `json:"required"`
		Executed    []string `json:"executed"`
	}{quintSHA(modelBytes), quintSHA(traceBytes), strings.TrimSpace(quint(t, "--version")), inventory.Required, executed})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "evidence.json"), evidence, 0o600); err != nil {
		t.Fatal(err)
	}
}
