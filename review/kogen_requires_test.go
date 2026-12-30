package review

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const kogenModulePrefix = "github.com/KogenAI/"

type modFile struct {
	Require []modRequire `json:"Require"`
}

type modRequire struct {
	Path     string `json:"Path"`
	Version  string `json:"Version"`
	Indirect bool   `json:"Indirect"`
}

type commitRefChecker func(ctx context.Context, modulePath, version, rev string) (bool, error)

func readModRequires(ctx context.Context, goModPath string) ([]modRequire, error) {
	out, err := exec.CommandContext(ctx, "go", "mod", "edit", "-json", goModPath).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go mod edit -json %s: %w: %s", goModPath, err, strings.TrimSpace(string(out)))
	}
	var parsed modFile
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parse go mod json: %w", err)
	}
	return parsed.Require, nil
}

func versionRevision(version string) string {
	idx := strings.LastIndex(version, "-")
	if idx < 0 {
		return version
	}
	rev := version[idx+1:]
	if len(rev) < 7 || !isLowerHex(rev) {
		return version
	}
	return rev
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isHex := c >= 'a' && c <= 'f'
		if !isDigit && !isHex {
			return false
		}
	}
	return len(s) > 0
}

func gitCommitOnBranchOrTag(ctx context.Context, repoDir, rev string) (bool, error) {
	if err := exec.CommandContext(ctx, "git", "-C", repoDir, "cat-file", "-e", rev+"^{commit}").Run(); err != nil {
		return false, nil
	}
	out, err := exec.CommandContext(ctx, "git", "-C", repoDir, "for-each-ref", "--contains", rev, "--format=%(refname)", "refs/heads", "refs/tags").CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("git for-each-ref %s: %w: %s", rev, err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func checkKogenRequires(ctx context.Context, goModPath string, onBranchOrTag commitRefChecker) ([]string, error) {
	requires, err := readModRequires(ctx, goModPath)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, r := range requires {
		if !strings.HasPrefix(r.Path, kogenModulePrefix) {
			continue
		}
		rev := versionRevision(r.Version)
		ok, err := onBranchOrTag(ctx, r.Path, r.Version, rev)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s %s: %v", r.Path, r.Version, err))
			continue
		}
		if !ok {
			problems = append(problems, fmt.Sprintf("%s %s: commit %s is not on any branch or tag", r.Path, r.Version, rev))
		}
	}
	return problems, nil
}

func initTestRepo(t *testing.T) (repoDir, mainCommit, tagCommit, orphanCommit string) {
	t.Helper()
	repoDir = t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}

	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "a.txt"), []byte("main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("commit", "-m", "main commit")
	mainCommit = run("rev-parse", "--short=12", "HEAD")

	run("checkout", "-b", "temp-tag")
	if err := os.WriteFile(filepath.Join(repoDir, "tag.txt"), []byte("tag\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "tag.txt")
	run("commit", "-m", "tag commit")
	run("tag", "v0.1.0")
	tagCommit = run("rev-parse", "--short=12", "HEAD")

	run("checkout", "-b", "temp-orphan", "main")
	if err := os.WriteFile(filepath.Join(repoDir, "orphan.txt"), []byte("orphan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "orphan.txt")
	run("commit", "-m", "orphan commit")
	orphanCommit = run("rev-parse", "--short=12", "HEAD")

	run("checkout", "main")
	run("branch", "-D", "temp-tag")
	run("branch", "-D", "temp-orphan")
	return repoDir, mainCommit, tagCommit, orphanCommit
}

func TestKogenRequiresBranchOrTagCheck(t *testing.T) {
	repoDir, mainCommit, tagCommit, orphanCommit := initTestRepo(t)
	ctx := t.Context()
	checker := func(ctx context.Context, _, _, rev string) (bool, error) {
		return gitCommitOnBranchOrTag(ctx, repoDir, rev)
	}

	cases := []struct {
		name         string
		goMod        string
		wantProblems []string
	}{
		{
			name: "commit on branch passes",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"github.com/KogenAI/kogen-loop v0.0.0-20261215193051-" + mainCommit + "\n)\n",
		},
		{
			name: "commit on tag passes",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"github.com/KogenAI/kogen-loop v0.0.0-20261215193051-" + tagCommit + "\n)\n",
		},
		{
			name: "non-kogen dependency is ignored",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"golang.org/x/text v0.43.0\n)\n",
		},
		{
			name: "orphan commit fails and names component and version",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-" + orphanCommit + "\n)\n",
			wantProblems: []string{
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-" + orphanCommit,
			},
		},
		{
			name: "unknown commit fails and names component and version",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-9cd7de2a8726\n)\n",
			wantProblems: []string{
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-9cd7de2a8726",
			},
		},
		{
			name: "multiple unreachable versions are all reported",
			goMod: "module example.com/app\n\ngo 1.27.2\n\nrequire (\n\t" +
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-" + orphanCommit + "\n\t" +
				"github.com/KogenAI/kogen-executor v0.0.0-20261215182608-deadbeef0000\n)\n",
			wantProblems: []string{
				"github.com/KogenAI/kogen-loop v0.0.0-20261215182608-" + orphanCommit,
				"github.com/KogenAI/kogen-executor v0.0.0-20261215182608-deadbeef0000",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			goModPath := filepath.Join(t.TempDir(), "go.mod")
			if err := os.WriteFile(goModPath, []byte(tc.goMod), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := checkKogenRequires(ctx, goModPath, checker)
			if err != nil {
				t.Fatalf("checkKogenRequires returned unexpected error: %v", err)
			}
			if len(got) != len(tc.wantProblems) {
				t.Fatalf("problems count: got %d (%v), want %d (%v)", len(got), got, len(tc.wantProblems), tc.wantProblems)
			}
			for i, want := range tc.wantProblems {
				if !strings.Contains(got[i], want) {
					t.Errorf("problem[%d]: got %q, want substring %q", i, got[i], want)
				}
			}
		})
	}
}

func TestRepoGoModKogenRequiresArePinned(t *testing.T) {
	requires, err := readModRequires(t.Context(), filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatalf("readModRequires: %v", err)
	}
	found := 0
	for _, r := range requires {
		if !strings.HasPrefix(r.Path, kogenModulePrefix) {
			continue
		}
		found++
		rev := versionRevision(r.Version)
		if rev == "" {
			t.Errorf("%s %s: got empty revision, want commit hash or tag", r.Path, r.Version)
		}
	}
	if found == 0 {
		t.Fatalf("kogen requires count: got 0, want > 0")
	}
}
