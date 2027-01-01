package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

func main() {
	root := flag.String("root", "", "candidate checkout")
	start := flag.String("start", "", "start commit")
	tree := flag.String("tree", "", "candidate tree")
	kind := flag.String("kind", "", "ordinary or request")
	flag.Parse()

	text := "# Sample\n\nSlug: sample\nModel: not applicable — no meaningful state\n"
	switch *kind {
	case "ordinary":
	case "request":
		text = "# Sample\n\nSlug: sample\nModel: not applicable — the request is the whole contract\n\n## Request\nChange app.txt.\n"
	default:
		fmt.Fprintf(os.Stderr, "unknown Intent kind %q\n", *kind)
		os.Exit(2)
	}
	m, err := review.MaterialOf(review.Input{
		Candidate: review.Candidate{Root: *root, Repo: git.New(*root, nil), Start: *start, Tree: *tree},
		Intent:    review.Intent{Slug: "sample", Text: text},
		Evidence:  review.Evidence{Pass: verify.Pass{Tree: *tree, Green: true, Clean: true}},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(m.Authority + "\n" + m.Source)
}
