package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitpkg "github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestMaterialCarriesTheLivingSpecOfTheCandidateTree(t *testing.T) {
	r := newEdgeRepo(t)
	r.write("spec/quint/turns.qnt", "module turns_start {}\n")
	r.write("spec/quint/custody.qnt", "module custody {}\n")
	r.write("spec/quint/notes.md", "QUINT_NOTES\n")
	r.write("spec/quint/nested/deep.qnt", "module nested {}\n")
	r.write("spec/features/review.feature", "Feature: review\n")
	r.write("spec/features/STEPS.md", "STEP_NOTES\n")
	r.write("spec/features/nested/deep.feature", "Feature: nested\n")
	r.write("spec/top.qnt", "module top {}\n")
	if err := os.Symlink("notes.md", filepath.Join(r.root, "spec/quint/link.qnt")); err != nil {
		t.Fatal(err)
	}
	gitlink := func() {
		r.git("update-index", "--add", "--cacheinfo", "160000,"+strings.Repeat("1", 40)+",spec/features/module.feature")
	}
	start := r.commit("start", gitlink)
	r.write("spec/quint/turns.qnt", "module turns_candidate {}\n")
	r.git("add", "spec/quint/turns.qnt")
	r.git("commit", "-qm", "candidate")
	tree := r.git("rev-parse", "HEAD^{tree}")
	r.write("spec/quint/turns.qnt", "module turns_checkout {}\n")
	c := Candidate{Root: r.root, Repo: gitpkg.New(r.root, nil), Start: start, Tree: tree}

	const want = "\n# spec/features/review.feature\n\nFeature: review\n\n" +
		"\n# spec/quint/custody.qnt\n\nmodule custody {}\n\n" +
		"\n# spec/quint/turns.qnt\n\nmodule turns_candidate {}\n\n"
	for _, tc := range []struct{ name, intent, next string }{
		{name: "ordinary", intent: testModelIntentText, next: "\n# Project instructions (README.md)"},
		{name: "request", intent: testRequestIntentText, next: "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := MaterialOf(Input{Candidate: c, Intent: Intent{Slug: "test", Text: tc.intent}, Evidence: Evidence{Pass: verify.Pass{Tree: tree, Green: true, Clean: true}}})
			if err != nil {
				t.Fatal(err)
			}
			_, after, found := strings.Cut(m.Authority, want)
			if !found {
				t.Fatalf("authority: got %q, want it to contain %q", m.Authority, want)
			}
			if !strings.HasPrefix(after, tc.next) {
				t.Errorf("after the living spec: got %q, want prefix %q", after, tc.next)
			}
			headings := strings.Count(m.Authority, "\n# spec/")
			if headings != 3 {
				t.Errorf("living spec sections: got %d, want 3 in %q", headings, m.Authority)
			}
		})
	}
}
