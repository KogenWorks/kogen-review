package review

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-verification/verify"
)

const requestIntentFixture = "# Intent\n\nModel: not applicable — the request is the whole contract\nAcceptance:\n\n## Request\n\nChange app.txt.\n"

func authorityOf(t *testing.T, intent string) string {
	t.Helper()
	root := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.test", "-c", "commit.gpgsign=false"}, args...)...)
		c.Dir = root
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, b, err)
		}
		return strings.TrimSpace(string(b))
	}
	run("init", "-q")
	if err := os.WriteFile(root+"/README.md", []byte("project readme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-qm", "start")
	start := run("rev-parse", "HEAD")
	if err := os.WriteFile(root+"/app.txt", []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "-qm", "candidate")
	tree := run("rev-parse", "HEAD^{tree}")
	m, err := MaterialOf(Input{Candidate: Candidate{Root: root, Repo: gitpkg.New(root, nil), Start: start, Tree: tree}, Intent: Intent{Slug: "test", Text: intent}, Evidence: Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}}})
	if err != nil {
		t.Fatal(err)
	}
	return m.Authority
}

func TestAuthorityOfARequestIntentWithoutAcceptanceFeature(t *testing.T) {
	t.Parallel()
	authority := authorityOf(t, requestIntentFixture)
	for _, gone := range []string{"# acceptance.feature", "# Project instructions", "# Testing rules", "project readme"} {
		if strings.Contains(authority, gone) {
			t.Errorf("authority of a request Intent carries %q", gone)
		}
	}
}

func TestAuthorityOfAModelIntentKeepsReadmeAndTestingRules(t *testing.T) {
	t.Parallel()
	quoting := "# Intent\n\nModel: not applicable — no model\nAcceptance:\n\n## Decisions\n\n```\n" + requestIntentFixture + "```\n"
	for _, intent := range []string{"# Intent\n", quoting} {
		authority := authorityOf(t, intent)
		for _, want := range []string{"# acceptance.feature\n\n" + noFeatureNotice, "# Project instructions (README.md)\n\nproject readme", "# Testing rules (docs/testing-rules.md)"} {
			if !strings.Contains(authority, want) {
				t.Errorf("authority of a model Intent lost %q", want)
			}
		}
	}
}

func TestRequestIntentIgnoresQuotedDesignReferenceAndLockedCopy(t *testing.T) {
	t.Parallel()
	const intent = "# Document fences\n\n" +
		"Slug: doc-fences\n" +
		"Model: not applicable — the request is the whole contract\n" +
		"Acceptance:\n\n" +
		"## Request\n\n" +
		"Example blocks:\n\n" +
		"```kogen-design-reference\n" +
		`[{"file":"screen.png","sha256":"0123456789abcdef","governs":"Whole view","capture":"screen.png"}]` + "\n" +
		"```\n\n" +
		"```kogen-locked-copy\n" +
		`[{"requirement":"R1","surface":"header","copy":"Save","role":"button","name":"Save"}]` + "\n" +
		"```\n"
	if got := designReferenceDeclarations(intent); len(got) != 0 {
		t.Errorf("designReferenceDeclarations on request Intent = %+v, want empty", got)
	}
	if got := lockedCopyDeclarations(intent); len(got) != 0 {
		t.Errorf("lockedCopyDeclarations on request Intent = %+v, want empty", got)
	}
	if got := lockedCopyProblems("approve", intent, nil); len(got) != 0 {
		t.Errorf("lockedCopyProblems on request Intent = %v, want empty", got)
	}
	if got := designReferenceMaterialGuidance(intent, nil); got != "" {
		t.Errorf("designReferenceMaterialGuidance on request Intent = %q, want empty", got)
	}
}
