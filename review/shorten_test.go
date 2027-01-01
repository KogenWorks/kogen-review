package review

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
)

// catalogLine is one line of n entries with the braces around them.
func catalogLine(n int) string {
	entries := make([]string, n)
	for i := range entries {
		entries[i] = fmt.Sprintf(`"k%d":%d`, i, i)
	}
	return "{" + strings.Join(entries, ",") + "}"
}

// changedMaterial is the material of a candidate that rewrites the start files (path to text)
// with the candidate files (a nil text deletes the path).
func changedMaterial(t *testing.T, start map[string]string, candidate map[string]*string) (Candidate, string, MaterialSet) {
	t.Helper()
	r := newEdgeRepo(t)
	for p, s := range start {
		r.write(p, s)
	}
	rev := r.commit("start", nil)
	for p, s := range candidate {
		if s == nil {
			r.remove(p)
			continue
		}
		r.write(p, *s)
	}
	r.commit("candidate", nil)
	return r.material(rev)
}

// lineDiff is Git's line diff of path between the candidate's start and tree.
func lineDiff(t *testing.T, c Candidate, tree, path string) string {
	t.Helper()
	d, err := c.Repo.Diff(c.Start, tree, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMaterialShowsALongLineByItsPieces(t *testing.T) {
	long := catalogLine(3000)
	one := strings.Replace(long, `"k900":900`, `"k900":901`, 1)
	for _, tc := range []struct {
		name          string
		before, after string
		to            string // the path after the change; empty: catalog.json
		want          []string
		markers       int // statements about a missing final newline
	}{
		{name: "a changed entry", markers: 2, before: long, after: one, want: []string{
			`"k899":899,` + "\n-\"k900\":900\n+\"k900\":901\n ,"}},
		{name: "an added space", markers: 2, before: long, after: strings.Replace(long, `"k900":900`, `"k900": 900`, 1), want: []string{
			"\n-\"k900\":900\n+\"k900\": 900\n"}},
		{name: "two far entries", markers: 2, before: long, after: strings.Replace(one, `"k2100":2100`, `"k2100":2101`, 1), want: []string{
			"\n-\"k900\":900\n+\"k900\":901\n", "...[14990 bytes left out]...", "\n-\"k2100\":2100\n+\"k2100\":2101\n"}},
		{name: "an added final newline", before: long, after: one + "\n", markers: 1, want: []string{
			"\n~\n\\ No newline at end of file (removed side)\n"}},
		{name: "a removed final newline", before: long + "\n", after: one, markers: 1, want: []string{
			"\n~\n\\ No newline at end of file (added side)\n"}},
		{name: "an unchanged long last line without a final newline", before: "x\n" + long, after: "y\n" + long, markers: 1, want: []string{
			"\n-x\n+y\n~\n {\"k0\":0,", "...[36381 bytes left out]...", "\"k2999\":2999}\n~\n\\ No newline at end of file\n"}},
		{name: "a renamed path", before: long + "\n", after: one + "\n", to: "data/index.json", want: []string{
			"rename from catalog.json\nrename to data/index.json\n", "\n-\"k900\":900\n+\"k900\":901\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			to, candidate := "catalog.json", map[string]*string{}
			if tc.to != "" {
				to, candidate["catalog.json"] = tc.to, nil
			}
			candidate[to] = &tc.after
			_, _, m := changedMaterial(t, map[string]string{"catalog.json": tc.before}, candidate)
			wantContains(t, m.Source, "\n\n"+shortenedNotice+"diff --git ", " bytes left out]...")
			wantContains(t, m.Source, tc.want...)
			if got := strings.Count(m.Source, "\\ No newline at end of file"); got != tc.markers {
				t.Errorf("newline statements: got %d, want %d", got, tc.markers)
			}
			if len(m.Source) >= 5000 {
				t.Errorf("source: got %d bytes, want under 5000", len(m.Source))
			}
		})
	}
}

func TestMaterialShowsChangedShortLinesWholeBesideALongLine(t *testing.T) {
	long := `{"a":1,"pad":"` + strings.Repeat("x", 8000) + `"}`
	other := strings.Replace(long, `"a":1`, `"a":2`, 1)
	between := strings.Repeat("step();\n", 10)
	for _, tc := range []struct {
		name, gap, before, after string
		want                     string
	}{
		{"joined in another hunk", between, "// disabled;\nrevoke();\n", "// disabled;revoke();\n", "\n-// disabled;\n-revoke();\n+// disabled;revoke();\n"},
		{"split in another hunk", between, "// disabled;revoke();\n", "// disabled;\nrevoke();\n", "\n-// disabled;revoke();\n+// disabled;\n+revoke();\n"},
		{"moved in another hunk", between, "alpha\nbeta gamma\n", "alpha beta\ngamma\n", "\n-alpha\n-beta gamma\n+alpha beta\n+gamma\n"},
		{"joined after the long line", "", "// disabled;\nrevoke();\n", "// disabled;revoke();\n", "\n-// disabled;\n-revoke();\n+// disabled;revoke();\n"},
		{"split after the long line", "", "// disabled;revoke();\n", "// disabled;\nrevoke();\n", "\n-// disabled;revoke();\n+// disabled;\n+revoke();\n"},
		// The pieces keep these line ends, so they stay shown by pieces.
		{"moved after the long line", "", "alpha\nbeta gamma\n", "alpha beta\ngamma\n", "\n-alpha\n~\n-beta gamma\n+alpha beta\n~\n+gamma\n~\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The long line changes where the lines are in another hunk, and else is context.
			first := long
			if tc.gap != "" {
				first = other
			}
			after := first + "\n" + tc.gap + tc.after
			_, _, m := changedMaterial(t, map[string]string{"app.js": long + "\n" + tc.gap + tc.before}, map[string]*string{"app.js": &after})
			wantContains(t, m.Source, tc.want)
		})
	}
}

func TestMaterialKeepsTheLineDiffWherePiecesDoNotReplaceIt(t *testing.T) {
	// line is a line of n bytes with several pieces.
	line := func(n int, first string) string {
		text := first + strings.Repeat(",entry", 100) + ","
		return text + strings.Repeat("x", n-len(text))
	}
	word := "word " + strings.Repeat("x", 8000) + "\n"
	term := "term " + strings.Repeat("x", 8000) + "\n"
	changed := func(s string) *string { return &s }
	for _, tc := range []struct {
		name, before string
		after        *string
		shortened    bool
	}{
		{"a line of 4096 bytes", line(4096, "a") + "\n", changed(line(4096, "b") + "\n"), false},
		{"a line of 4097 bytes", line(4097, "a") + "\n", changed(line(4097, "b") + "\n"), true},
		{"a deleted file", line(8000, "a") + "\n", nil, false},
		{"a wholly changed line", word, changed(term), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, tree, m := changedMaterial(t, map[string]string{"app.js": tc.before}, map[string]*string{"app.js": tc.after})
			if d := lineDiff(t, c, tree, "app.js"); strings.Contains(m.Source, d) == tc.shortened {
				t.Errorf("line diff in the source: got %t, want %t", !tc.shortened, tc.shortened)
			}
			if got := strings.Contains(m.Source, shortenedNotice); got != tc.shortened {
				t.Errorf("notice: got %t, want %t", got, tc.shortened)
			}
		})
	}
}

func TestShortenUnchangedCutsBetweenCharacters(t *testing.T) {
	// "é" is two bytes, so 200 bytes from either end of this text fall inside a character.
	text := "a" + strings.Repeat("é", 300) + "b"
	want := "a" + strings.Repeat("é", 99) + "...[204 bytes left out]..." + strings.Repeat("é", 99) + "b"
	if got := shortenUnchanged(text, true, true); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMaterialLocatesAShortenedBlock(t *testing.T) {
	before := catalogLine(3000) + "\n"
	after := strings.Replace(before, `"k900":900`, `"k900":901`, 1)
	c, tree, m := changedMaterial(t, map[string]string{"catalog.json": before}, map[string]*string{"catalog.json": &after})
	manifest, segments, ranges, err := materialManifestAt(c.Repo, c.Start, tree, m.Files, m.Texts, m.Source, diffFirstHeading)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := entryOf(t, m.Files, "catalog.json")
	if got, want := fmt.Sprint(manifest[i]["diff_stat"]), "map[added:1 deleted:1]"; got != want {
		t.Errorf("diff_stat: got %s, want %s", got, want)
	}
	found := segmentsOf(segments, "catalog.json", "diff")
	if len(found) != 1 {
		t.Fatalf("diff segments: got %v, want 1", found)
	}
	block := m.Source[found[0].Start:found[0].End]
	if !strings.HasPrefix(block, shortenedNotice+"diff --git ") {
		t.Errorf("block: got %.200q, want the notice first", block)
	}
	lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	got := rangesOf(ranges, "catalog.json")
	if len(got) != 1 || lines[got[0].First-1] != "@@ -1 +1 @@" || got[0].Last != len(lines) {
		t.Errorf("hunk ranges: got %v, want one from the @@ line to line %s", got, strconv.Itoa(len(lines)))
	}
}

func TestReviewInPartsCutsShortenedBlocksWhole(t *testing.T) {
	r := newEdgeRepo(t)
	long := catalogLine(3000) + "\n"
	for i := range 40 {
		r.write(fmt.Sprintf("data/part-%d.json", i+10), long)
	}
	start := r.commit("start", nil)
	for i := range 40 {
		r.write(fmt.Sprintf("data/part-%d.json", i+10), strings.Replace(long, `"k900":900`, `"k900":901`, 1))
	}
	r.commit("candidate", nil)
	c, tree, m := r.material(start)
	blocks, err := materialBlocks(c, tree, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 40 {
		t.Fatalf("located blocks: got %d, want 40", len(blocks))
	}
	// The prompt limit leaves room for a few of the blocks in each part.
	x := &wideExec{limit: 20000, size: func(b executor.Brief) int { return len(b.Dynamic) }}
	_, _, _, _, err = wideReviewWith(t, r, start, x)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.briefs) < 2 {
		t.Fatalf("parts: got %d, want more than 1", len(x.briefs))
	}
	for _, b := range blocks {
		text := m.PartsSource[b.Start:b.End]
		n := 0
		for _, brief := range x.briefs {
			if strings.Contains(brief.Dynamic, text) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("parts with the whole block of %s: got %d, want 1", b.Path, n)
		}
	}
}
