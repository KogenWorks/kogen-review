//go:build spec

package spec_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-coordinator/route"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-review/review"
	"github.com/KogenAI/kogen-verification/verify"
)

const plainFeature = "Feature: P\n  Scenario: Ok\n    Then ok\n"

func plainRepo(t *testing.T, start map[string]string, edits map[string][]byte, deletions ...string) (review.Input, *specEnv) {
	t.Helper()
	return makeRepoInput(t, "p", "# P\n\nSlug: p\nModel: not applicable — p\n", plainFeature, start, edits, deletions)
}

func material(t *testing.T, in review.Input) review.MaterialSet {
	t.Helper()
	m, err := review.MaterialOf(in)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func judge(t *testing.T, in review.Input, env *specEnv, args any, input []any) (*review.Verdict, string) {
	t.Helper()
	raw := mustJSON(t, args)
	v, problems, err := review.Validate(in, env, decodeMap(t, raw), input)
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	if (v == nil) == (len(problems) == 0) {
		t.Fatalf("%s: verdict=%+v problems=%q", raw, v, problems)
	}
	return v, strings.Join(problems, "\n")
}

func refused(t *testing.T, in review.Input, env *specEnv, args any, input []any, names ...string) string {
	t.Helper()
	v, text := judge(t, in, env, args, input)
	if v != nil {
		t.Fatalf("accepted: %s", mustJSON(t, args))
	}
	for _, n := range names {
		if !strings.Contains(text, n) {
			t.Fatalf("refusal of %s does not name %q: %s", mustJSON(t, args), n, text)
		}
	}
	return text
}

func accepted(t *testing.T, in review.Input, env *specEnv, args any, input []any) *review.Verdict {
	t.Helper()
	v, text := judge(t, in, env, args, input)
	if v == nil {
		t.Fatalf("refused %s: %s", mustJSON(t, args), text)
	}
	return v
}

func finding(path string, line int, severity, message string) map[string]any {
	return map[string]any{"path": path, "line": line, "severity": severity, "message": message}
}

func approval(findings ...map[string]any) map[string]any {
	list := []any{}
	for _, f := range findings {
		list = append(list, f)
	}
	return map[string]any{"verdict": "approve", "findings": list}
}

func changes(reason string, findings ...map[string]any) map[string]any {
	a := approval(findings...)
	a["verdict"], a["cannot_repair"] = "changes", reason
	return a
}

func promise(pattern string, fn func(t *testing.T, w *reviewWorld)) stepBinding {
	return stepBinding{re: regexp.MustCompile("^" + regexp.QuoteMeta(pattern) + "$"), fn: func(t *testing.T, w *reviewWorld, _ gherkinStep, _ []string) { fn(t, w) }}
}

func promiseBindings() []stepBinding {
	return []stepBinding{
		promise("the catalog holds exactly the changed paths with their Git mode, object, size and SHA-256, and diffs and added texts are whole", promiseCatalog),
		promise("only the exact request model line before the first section and an exact Request section make a request Intent", promiseRequestLine),
		promise("shortening starts past 4096 bytes and keeps every changed piece and every short hunk", promiseShorten),
		promise("manifest changes beyond versions are flagged while added and deleted support files are not", promiseShared),
		promise("an owner-only execute bit is enough for the screen guidance", promiseScreenBit),
		promise("line bounds, path forms and suggestions hold at their edges", promiseLines),
		promise("every offending location is named and findings differing in any one field are all kept", promiseSeverity),
		promise("cannot_repair counts only in a blocking message and never on approve", promiseCannotRepair),
		promise("probe, scenario and check citations are judged on every eligibility rule", promiseEvidence),
		promise("a requirement listed by an accepted approval cannot be dropped after its repair", promiseRetention),
		promise("every locked fact of every obligation is matched exactly and no expected value is echoed", promiseLocked),
		promise("only successful image opens and decisions under omissions count", promiseDesign),
		promise("trailing text that is not JSON is rejected too", promiseTrailing),
		promise("every blocker of a changes verdict is recorded in Account", promiseBlockers),
		promise("the allowances permit three refusals and three separated prose turns", promiseAllowances),
		promise("each refused request resets once, with a small handoff that keeps undelivered feedback", promiseReset),
		promise("the parts carry the whole review source in order, one per session, and each prompt fits", promiseParts),
		promise("less than 6000 bytes of room for source stops the review and more does not", promiseRoom),
		promise("only large files marked in their first five lines with configured commands are regenerated in a scratch copy", promiseGenerated),
		promise("initial verification is on disk before the first provider request", promiseVerifyFirst),
	}
}

func promiseCatalog(t *testing.T, _ *reviewWorld) {
	promiseBinary(t)
	in, _ := plainRepo(t, map[string]string{"keep.txt": "same\n", "edit.txt": "one\n", "gone.txt": "gone line\n"},
		map[string][]byte{"edit.txt": []byte("two\n"), "new.txt": []byte("first\nsecond\nthird\n")}, "gone.txt")
	in.Candidate.Tree = refreshTree(t, &in)
	m := material(t, in)
	var paths []string
	for _, f := range m.Files {
		p := f["path"].(string)
		paths = append(paths, p)
		rev := in.Candidate.Tree
		if f["status"] == "deleted" {
			rev = in.Candidate.Start
		}
		listed := strings.Fields(runGit(t, in.Candidate.Root, "ls-tree", rev, "--", p))
		content := runGit(t, in.Candidate.Root, "cat-file", "blob", listed[2]) + "\n"
		if f["mode"] != listed[0] || f["git_object"] != listed[2] || f["bytes"] != len(content) || f["sha256"] != sha256Hex([]byte(content)) {
			t.Fatalf("catalog entry %v does not match Git %v", f, listed)
		}
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"edit.txt", "gone.txt", "new.txt"}) {
		t.Fatalf("catalog paths %v", paths)
	}
	for _, want := range []string{"\n-gone line\n", "\n-one\n", "\n+two\n", "new.txt (added; mode 100644)", "read in checkout"} {
		if !strings.Contains(m.Source, want) {
			t.Fatalf("source missing %q:\n%s", want, m.Source)
		}
	}
	if strings.Contains(m.Source, "\nfirst\nsecond\nthird\n") {
		t.Fatalf("diff-first source embedded full added file content:\n%s", m.Source)
	}
	fullIn := in
	fullIn.FullContext = true
	fullMat := material(t, fullIn)
	if !strings.Contains(fullMat.Source, "\nfirst\nsecond\nthird\n") {
		t.Fatalf("full-context source missing added file content:\n%s", fullMat.Source)
	}
	for _, heading := range []string{"# Testing rules (docs/testing-rules.md)\n"} {
		_, after, ok := strings.Cut(m.Authority, heading)
		body, _, _ := strings.Cut(after, "# Protected paths")
		if !ok || len(strings.TrimSpace(body)) < 200 {
			t.Fatalf("testing rules are empty")
		}
	}
	allowed, _ := plainRepo(t, map[string]string{"guard.sh": "check one\n"}, map[string][]byte{"guard.sh": []byte("check two\n")})
	allowed.Candidate.Protected = []string{"guard.sh"}
	allowed.Candidate.AllowedProtected = []project.ProtectedEdit{{Path: "guard.sh", Reason: "run the new suite"}}
	shown := material(t, allowed)
	if !strings.Contains(shown.Source, "\n-check one\n+check two\n") || !strings.Contains(shown.Authority, "\n- guard.sh: run the new suite\n") {
		t.Fatalf("allowed protected edit got source %q and authority %q, want the full diff and the listed reason", shown.Source, shown.Authority)
	}
}

func promiseBinary(t *testing.T) {
	in, _ := plainRepo(t, map[string]string{"a": "a\n"}, map[string][]byte{"nul.bin": []byte("NULSENTINEL\x00tail\n")})
	src := material(t, in).Source
	if !strings.Contains(src, "(binary)") || strings.Contains(src, "NULSENTINEL") {
		t.Fatalf("a file with a NUL byte is not marked binary:\n%s", src)
	}
}

func promiseRequestLine(t *testing.T, _ *reviewWorld) {
	const line = "Model: not applicable — the request is the whole contract"
	if !review.IsRequestIntent("# T\n\n" + line + "\n\n## Request\nx\n") {
		t.Fatal("request Intent not recognized")
	}
	for _, text := range []string{
		"# T\n\n" + line + " and more\n\n## Request\nx\n",
		"# T\n\n  " + line + "\n\n## Request\nx\n",
		"# T\n\n" + line + "\n\n## Requests\nx\n",
		"# T\n\n" + line + "\n\n### Request\nx\n",
		"# T\n\n" + line + "\n\n## Why\nx\n",
		"# T\n\n## Why\n" + line + "\n\n## Request\nx\n",
	} {
		if review.IsRequestIntent(text) {
			t.Fatalf("not a request Intent: %q", text)
		}
	}
}

func promiseShorten(t *testing.T, _ *reviewWorld) {
	sized := func(length int, tail string) string {
		body := strings.Repeat("word,", length/5+1)
		return body[:length-len(tail)] + tail
	}
	for _, c := range []struct {
		length int
		short  bool
	}{{4096, false}, {4097, true}} {
		in, _ := plainRepo(t, map[string]string{"l.txt": sized(c.length, "OLD") + "\n"}, map[string][]byte{"l.txt": []byte(sized(c.length, "NEW") + "\n")})
		src := material(t, in).Source
		whole := strings.Contains(src, "\n+"+sized(c.length, "NEW")+"\n")
		if whole == c.short {
			t.Fatalf("line of %d bytes: shown whole = %v", c.length, whole)
		}
	}
	filler := strings.Repeat("unchanged,", 450)
	short := "s1\ns2\ns3\ns4\ns5\ns6\ns7\ns8\ns9\ns10\n"
	in, _ := plainRepo(t, map[string]string{"m.txt": "[OLDA," + filler + ",OLDB," + filler + ",OLDC]\n" + short + "OLDSHORT line here\n"},
		map[string][]byte{"m.txt": []byte("[NEWA," + filler + ",NEWB," + filler + ",NEWC]\n" + short + "NEWSHORT line here\n")})
	src := material(t, in).Source
	for _, want := range []string{"\n-OLDA\n", "\n+NEWA\n", "\n-OLDB\n", "\n+NEWB\n", "\n-OLDC\n", "\n+NEWC\n", "\n-OLDSHORT line here\n+NEWSHORT line here\n"} {
		if !strings.Contains(src, want) {
			t.Fatalf("shortened diff missing %q:\n%.3000s", want, src)
		}
	}
}

func promiseShared(t *testing.T, _ *reviewWorld) {
	const mod = "module m\n\ngo 1.27.2\n\nrequire example.com/dep v1.0.0\n"
	in, _ := plainRepo(t, map[string]string{"go.mod": mod, "test/support/gone.go": "package support\n// gone\n", "a": "a\n"},
		map[string][]byte{"go.mod": []byte(mod + "\nreplace example.com/dep => ../dep\n"), "test/support/added.go": []byte("package support\nvar Added = 2\n")}, "test/support/gone.go")
	src := material(t, in).Source
	if !strings.Contains(src, "shared test support changed: go.mod\n") {
		t.Fatalf("go.mod replace not flagged alone:\n%.1500s", src)
	}
	only, _ := plainRepo(t, map[string]string{"test/spec_helper.rb": "one\n"}, map[string][]byte{"test/spec_helper.rb": []byte("two\n")})
	if !strings.Contains(material(t, only).Source, "shared test support changed: test/spec_helper.rb\n") {
		t.Fatal("spec_helper.rb not flagged")
	}
}

func promiseScreenBit(t *testing.T, w *reviewWorld) {
	screen := filepath.Join(w.in.Candidate.Root, "scripts/screen")
	if err := os.Chmod(screen, 0o700); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(material(t, w.in).Authority, "# Screen review") {
		t.Fatal("no screen guidance for mode 0700")
	}
}

func promiseLines(t *testing.T, _ *reviewWorld) {
	in, env := plainRepo(t, map[string]string{"nl.txt": "a\nb\n", "bare.txt": "a\nb", "keep/unchanged.go": "u\n", "x/changed.go": "c\n", "etc/hosts": "h\n"},
		map[string][]byte{"nl.txt": []byte("a\nB\n"), "bare.txt": []byte("a\nB"), "x/changed.go": []byte("d\n")})
	for _, p := range []string{"nl.txt", "bare.txt"} {
		accepted(t, in, env, approval(finding(p, 1, "note", "n")), nil)
		accepted(t, in, env, approval(finding(p, 2, "note", "n")), nil)
		refused(t, in, env, approval(finding(p, 3, "note", "n")), nil, p+":3")
		refused(t, in, env, approval(finding(p, -1, "note", "n")), nil, p)
	}
	refused(t, in, env, approval(finding(filepath.Join(in.Candidate.Root, "nl.txt"), 1, "note", "n")), nil)
	refused(t, in, env, approval(finding("keep/../../nl.txt", 1, "note", "n")), nil)
	refused(t, in, env, approval(finding("/etc/hosts", 1, "note", "n")), nil, "/etc/hosts")
	refused(t, in, env, approval(finding("nl.txt", 1, "warning", "n")), nil, "severity")
	if text := refused(t, in, env, approval(finding("unchanged.go", 1, "note", "n")), nil); strings.Contains(text, "did you mean") {
		t.Fatalf("suggested an unchanged path: %s", text)
	}
	refused(t, in, env, approval(finding("changed.go", 1, "note", "n")), nil, "; did you mean x/changed.go")
}

func promiseSeverity(t *testing.T, w *reviewWorld) {
	in, env := plainRepo(t, map[string]string{"a.txt": "1\n2\n", "b.txt": "1\n2\n"}, map[string][]byte{"a.txt": []byte("1\nx\n"), "b.txt": []byte("1\ny\n")})
	refused(t, in, env, approval(finding("a.txt", 1, "blocking", "one"), finding("b.txt", 2, "blocking", "two")), nil, "a.txt:1", "b.txt:2")
	refused(t, in, env, changes("r", finding("a.txt", 2, "note", "r"), finding("b.txt", 1, "note", "r")), nil, "a.txt:2", "b.txt:1")
	base := finding("a.txt", 1, "blocking", "why")
	distinct := []map[string]any{base, finding("b.txt", 1, "blocking", "why"), finding("a.txt", 2, "blocking", "why"), finding("a.txt", 1, "note", "why"), finding("a.txt", 1, "blocking", "why not")}
	v := accepted(t, in, env, changes("why", append(distinct, base)...), nil)
	if len(v.Findings) != len(distinct) {
		t.Fatalf("kept %d of %d distinct findings: %v", len(v.Findings), len(distinct), v.Findings)
	}
}

func promiseCannotRepair(t *testing.T, w *reviewWorld) {
	refused(t, w.in, w.env, changes("locked file", finding("app.txt", 1, "blocking", "other"), finding("app.txt", 2, "note", "locked file")), nil)
	empty := approval()
	empty["cannot_repair"] = ""
	refused(t, w.in, w.env, empty, nil)
}

func promiseEvidence(t *testing.T, _ *reviewWorld) {
	in, env := plainRepo(t, map[string]string{"app.txt": "a\n", "pkg/mod.go": "package pkg\n"}, map[string][]byte{"app.txt": []byte("b\n")})
	tree := in.Candidate.Tree
	zero, one := 0, 1
	in.Evidence.Pass = verify.Pass{N: 1, Clean: true, Green: true, Tree: tree,
		Checks: []verify.CommandResult{{Name: "unit", Status: 0}},
		Acceptance: &verify.Acceptance{Scenarios: []verify.ScenarioResult{
			{Name: "Skipped one", Status: "skipped"}, {Name: "Unrun one", Status: "not_run"}, {Name: "Passing", Status: "passed"},
		}}}
	run := func(ref, command string, status *int, on string) review.ProbeRun {
		return review.ProbeRun{Ref: ref, Command: command, Status: status, Tree: on}
	}
	raw, err := (review.Session{ProbeRuns: []review.ProbeRun{
		run("probe-1", "true", &zero, tree), run("probe-2", "printf hi", &zero, tree), run("probe-3", "ls pkg", &zero, tree),
		run("probe-4", "cat app.txt", &zero, "older-tree"), run("probe-5", "grep z app.txt", &one, tree), run("probe-6", "wc app.txt", nil, tree),
		run("probe-7", "ls nosuchdir", &zero, tree),
	}}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	pass := in.Evidence.Pass
	in.Checkpoint = &review.Checkpoint{Stage: route.StageReview, Pass: &pass, Session: raw}
	with := func(evidence, ref string) map[string]any {
		a := approval()
		a["requirements"] = []any{map[string]any{"requirement": "R", "evidence": evidence, "ref": ref, "met": true}}
		return a
	}
	for _, ref := range []string{"true", "printf hi", "probe-1", "probe-2", "cat app.txt", "probe-4", "grep z app.txt", "probe-5", "wc app.txt", "ls nosuchdir", "probe-99", "never ran"} {
		refused(t, in, env, with("probe", ref), nil)
	}
	accepted(t, in, env, with("probe", "ls pkg"), nil)
	accepted(t, in, env, with("probe", "probe-3"), nil)
	refused(t, in, env, with("acceptance", "Skipped one"), nil)
	refused(t, in, env, with("acceptance", "Unrun one"), nil)
	accepted(t, in, env, with("acceptance", "Passing"), nil)
	refused(t, in, env, with("none", ""), nil)
	older := in
	older.Evidence.Pass.Tree = "older-tree"
	refused(t, older, env, with("acceptance", "Passing"), nil)
	refused(t, older, env, with("check", "unit"), nil)
	unmet := []any{map[string]any{"requirement": "Keep it", "evidence": "check", "ref": "unit", "met": false}, map[string]any{"requirement": "keep  IT", "evidence": "check", "ref": "unit", "met": true}}
	merged := changes("locked", finding("app.txt", 1, "blocking", "locked: Keep it"))
	merged["requirements"] = unmet
	if v := accepted(t, in, env, merged, nil); len(v.Requirements) != 1 || v.Requirements[0].Met {
		t.Fatalf("unmet did not win: %+v", v.Requirements)
	}
	both := approval()
	both["requirements"] = unmet
	refused(t, in, env, both, nil, "Keep it")
	noteOnly := changes("locked", finding("app.txt", 1, "blocking", "locked"), finding("app.txt", 1, "note", "Keep it"))
	noteOnly["requirements"] = unmet[:1]
	refused(t, in, env, noteOnly, nil, "Keep it")
}

func promiseRetention(t *testing.T, _ *reviewWorld) {
	in, env := plainRepo(t, map[string]string{"app.txt": "start\n"}, map[string][]byte{"app.txt": []byte("candidate\n")})
	in.Evidence.Pass.Checks = []verify.CommandResult{{Name: "unit", Status: 0}}
	tree := func(content string) string {
		writeText(t, filepath.Join(in.Candidate.Root, "app.txt"), content)
		out, err := in.Candidate.Repo.Tree(in.Candidate.Start, nil)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	broken, repaired := tree("broken\n"), tree("repaired\n")
	tree("candidate\n")
	env.verifies = []verify.Pass{{N: 2, Clean: true, Tree: broken, Failing: []string{"unit"}}, {N: 3, Clean: true, Green: true, Tree: repaired}}
	listed := `{"verdict":"approve","findings":[],"requirements":[{"requirement":"Stays listed","evidence":"test","ref":"unit","met":true}]}`
	env.answers = []*provider.Response{
		toolCall("c1", "write_file", `{"path":"app.txt","content":"broken\n"}`),
		submitCall(listed),
		toolCall("c2", "write_file", `{"path":"app.txt","content":"repaired\n"}`),
		toolCall("s2", "submit_review", `{"verdict":"approve","findings":[]}`),
		toolCall("s3", "submit_review", listed),
	}
	res, err := review.Independent{}.Review(context.Background(), in, env)
	if err != nil || res.Record.Verdict != "approve" || len(env.requests) != 5 {
		t.Fatalf("dropping a listed requirement was accepted: requests=%d err=%v", len(env.requests), err)
	}
	if mustJSON(t, env.requests[2].Input[0]) != mustJSON(t, env.requests[0].Input[0]) {
		t.Fatal("repair did not stay in the same conversation")
	}
}

func promiseLocked(t *testing.T, _ *reviewWorld) {
	decl := func(req, suffix string) string {
		return `{"requirement":"` + req + `","surface":"Surf` + suffix + `","copy":"Copy` + suffix + `","role":"Role` + suffix + `","name":"Name` + suffix + `"}`
	}
	intent := "# L\n\nSlug: p\nModel: not applicable — l\n\n```kogen-locked-copy\n[" + decl("First lock", "Qa") + "," + decl("Second lock", "Zb") + "]\n```\n"
	in, env := makeRepoInput(t, "p", intent, plainFeature, map[string]string{"a": "a\n"}, map[string][]byte{"a": []byte("b\n")}, nil)
	in.Evidence.Pass.Checks = []verify.CommandResult{{Name: "ui", Status: 0}}
	row := func(req, suffix string, edit func(map[string]any)) map[string]any {
		rendered := map[string]any{"surface": "Surf" + suffix, "copy": "Copy" + suffix, "role": "Role" + suffix, "name": "Name" + suffix}
		if edit != nil {
			edit(rendered)
		}
		return map[string]any{"requirement": req, "evidence": "check", "ref": "ui", "met": true, "rendered": rendered}
	}
	submit := func(rows ...map[string]any) map[string]any {
		a := approval()
		list := []any{}
		for _, r := range rows {
			list = append(list, r)
		}
		a["requirements"] = list
		return a
	}
	accepted(t, in, env, submit(row("  first   LOCK ", "Qa", nil), row("Second lock", "Zb", nil)), nil)
	silent := func(text string, values ...string) {
		for _, v := range values {
			if strings.Contains(strings.ToLower(text), strings.ToLower(v)) {
				t.Fatalf("refusal echoes %q: %s", v, text)
			}
		}
	}
	silent(refused(t, in, env, submit(row("First lock", "Qa", nil)), nil, "Second lock"), "CopyZb", "RoleZb", "NameZb")
	for _, field := range []string{"surface", "copy", "role", "name"} {
		for _, bad := range []any{"other", "x " + field, nil, 7, "CASE", "SPACE"} {
			edit := func(r map[string]any) {
				switch bad {
				case nil:
					delete(r, field)
				case "CASE":
					r[field] = strings.ToUpper(r[field].(string))
				case "SPACE":
					r[field] = r[field].(string) + " "
				default:
					r[field] = bad
				}
			}
			text := refused(t, in, env, submit(row("First lock", "Qa", edit), row("Second lock", "Zb", nil)), nil, field)
			silent(text, "SurfQa", "CopyQa", "RoleQa", "NameQa")
		}
	}
}

func promiseDesign(t *testing.T, w *reviewWorld) {
	capRel := w.checks["capRel"].(string)
	refSHA, capSHA := w.checks["refSHA"].(string), w.checks["capSHA"].(string)
	call := func(id, path string, output any) []any {
		return []any{
			map[string]any{"type": "function_call", "call_id": id, "name": "view_image", "arguments": `{"path":"` + path + `"}`},
			map[string]any{"type": "function_call_output", "call_id": id, "output": output},
		}
	}
	image := []any{map[string]any{"type": "input_image"}}
	opened := slices.Concat(call("v1", "design/home.png", image), call("v2", capRel, image))
	failed := slices.Concat(call("v1", "design/home.png", "error: cannot open"), call("v2", capRel, "error: cannot open"))
	row := func(tree string, diffs ...any) map[string]any {
		same := "yes"
		if len(diffs) > 0 {
			same = "no"
		} else {
			diffs = []any{}
		}
		a := approval()
		a["design_references"] = []any{map[string]any{"file": "design/home.png", "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree, "same": same, "differences": diffs}}
		return a
	}
	tree := w.in.Candidate.Tree
	knowledge := func(body string) {
		writeText(t, filepath.Join(w.in.Candidate.Root, ".kogen/local/knowledge/review.md"), "# Review knowledge\n\n"+body)
	}
	accepted(t, w.in, w.env, row(tree), opened)
	refused(t, w.in, w.env, row(tree), failed)
	refused(t, w.in, w.env, row("another-tree"), opened, "capture_tree")
	const diff = "Toolbar height is 4pt taller"
	for _, body := range []string{
		"## Notes\n\n### Taller toolbar (DEC-42, accepted decision)\n",
		"## Active omissions\n\n### Other (DEC-7, accepted decision)\n",
		"## Active omissions\n\n### Taller toolbar (DEC-42, proposed)\n",
		"## Retired omissions\n\n### Taller toolbar (DEC-42, accepted decision)\n",
		"## Rejected omissions\n\n### Taller toolbar (DEC-42, accepted decision)\n",
		"## Superseded omissions\n\n### Taller toolbar (DEC-42, accepted decision)\n",
		"## Active omissions\n\n```\n### Taller toolbar (DEC-42, accepted decision)\n```\n",
	} {
		knowledge(body)
		refused(t, w.in, w.env, row(tree, diff), opened)
	}
	knowledge("## Active omissions\n\n### Taller toolbar (DEC-42, accepted decision)\n")
	refused(t, w.in, w.env, row(tree, "Missing icon"), opened)
	refused(t, w.in, w.env, row(tree, diff, "Missing icon"), opened)
	if v := accepted(t, w.in, w.env, row(tree, diff), opened); len(v.AcceptedDifferences) != 1 || !strings.Contains(v.AcceptedDifferences[0], diff) {
		t.Fatalf("accepted differences: %v", v.AcceptedDifferences)
	}
}

func promiseTrailing(t *testing.T, w *reviewWorld) {
	for _, tail := range []string{" garbage", " 1", " {", "]"} {
		if _, err := review.DecodeSession(append(slices.Clone(w.sessionEncoded), []byte(tail)...)); err == nil {
			t.Fatalf("DecodeSession accepted trailing %q", tail)
		}
	}
	if _, err := review.DecodeSession(append(slices.Clone(w.sessionEncoded), []byte("\n \n")...)); err != nil {
		t.Fatalf("trailing whitespace refused: %v", err)
	}
}

func promiseBlockers(t *testing.T, _ *reviewWorld) {
	in, env := plainRepo(t, map[string]string{"app.txt": "a\nb\n"}, map[string][]byte{"app.txt": []byte("c\nd\n")})
	env.answers = []*provider.Response{submitCall(`{"verdict":"changes","cannot_repair":"locked","findings":[{"path":"app.txt","line":1,"severity":"blocking","message":"locked first"},{"path":"app.txt","line":2,"severity":"blocking","message":"locked second"}]}`)}
	res, _ := review.Independent{}.Review(context.Background(), in, env)
	if res.Account == nil || res.Account.Effect.Blockers != 2 || len(res.Account.Effect.Defects) != 2 {
		t.Fatalf("blockers not all recorded: %+v", res.Account)
	}
}

func promiseAllowances(t *testing.T, _ *reviewWorld) {
	read := func(n int) *provider.Response {
		return toolCall(fmt.Sprintf("r%d", n), "read_file", fmt.Sprintf(`{"path":"app.txt","offset":%d}`, n))
	}
	bad := submitCall(`{"verdict":"nope","findings":[]}`)
	good := submitCall(`{"verdict":"approve","findings":[]}`)
	for name, answers := range map[string][]*provider.Response{
		"refusals": {bad, bad, bad, good},
		"prose":    {proseResponse("p"), good},
		"three":    {proseResponse("p1"), read(1), proseResponse("p2"), read(2), proseResponse("p3"), good},
	} {
		in, env := plainRepo(t, map[string]string{"app.txt": "a\n"}, map[string][]byte{"app.txt": []byte("b\n")})
		env.answers = answers
		if res, err := (review.Independent{}).Review(context.Background(), in, env); err != nil || res.Record.Verdict != "approve" {
			t.Fatalf("%s: within the allowance but stopped: %v", name, err)
		}
	}
}

func promiseReset(t *testing.T, _ *reviewWorld) {
	over := sys.Fail("candidate", "context_budget_exceeded", "too big", 1)
	in, env := plainRepo(t, map[string]string{"app.txt": strings.Repeat("bulk line of text\n", 1500)}, map[string][]byte{"other.txt": []byte("b\n")})
	env.reqErrs = []error{nil, over, nil, over, nil}
	env.answers = []*provider.Response{
		toolCall("r1", "read_file", `{"path":"app.txt"}`),
		toolCall("r2", "read_file", `{"path":"other.txt"}`),
		submitCall(`{"verdict":"approve","findings":[]}`),
	}
	res, err := review.Independent{}.Review(context.Background(), in, env)
	if err != nil || res.Record.Verdict != "approve" {
		t.Fatalf("two separate overflows: %v", err)
	}
	for _, f := range []string{"review-1-window-1.json", "review-1-window-2.json"} {
		if _, err := os.Stat(filepath.Join(env.dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	opening, resent := env.requests[0].Input, env.requests[2].Input
	if len(resent) != len(opening)+1 || mustJSON(t, resent[:len(opening)]) != mustJSON(t, opening) || len(mustJSON(t, resent[len(opening)])) > 2000 {
		t.Fatalf("reset is not the opening plus a small handoff: %d items after %d", len(resent), len(opening))
	}

	in2, env2 := plainRepo(t, map[string]string{"app.txt": "start\n"}, map[string][]byte{"app.txt": []byte("candidate\n")})
	writeText(t, filepath.Join(in2.Candidate.Root, "app.txt"), "broken\n")
	broken, err := in2.Candidate.Repo.Tree(in2.Candidate.Start, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(in2.Candidate.Root, "app.txt"), "candidate\n")
	env2.verifies = []verify.Pass{{N: 2, Clean: true, Green: false, Tree: broken, Failing: []string{"unit"}}}
	env2.reqErrs = []error{nil, nil, over, over}
	env2.answers = []*provider.Response{
		toolCall("c1", "write_file", `{"path":"app.txt","content":"broken\n"}`),
		submitCall(`{"verdict":"approve","findings":[]}`),
	}
	review.Independent{}.Review(context.Background(), in2, env2)
	if len(env2.requests) != 4 || !strings.Contains(mustJSON(t, env2.requests[3].Input), "feedback pass 2") {
		t.Fatalf("undelivered verification feedback was lost: %d requests", len(env2.requests))
	}
}

func partsInput(t *testing.T, padding int) (review.Input, *specEnv) {
	t.Helper()
	intent := "# Parts\n\nSlug: p\nModel: not applicable — p\n" + strings.Repeat("authority ", padding)
	in, env := makeRepoInput(t, "p", intent, plainFeature, map[string]string{"base.txt": "x\n"}, map[string][]byte{
		"a.txt": []byte(strings.Repeat("line-a-payload-0123456789\n", 700)),
		"b.txt": []byte(strings.Repeat("line-b-payload-9876543210\n", 700)),
	}, nil)
	in.FullContext = true
	return in, env
}

func externalRun(in review.Input, env *specEnv, t *testing.T, limit int) (*specExecutor, review.Result, error) {
	ex := &specExecutor{t: t, promptLimit: limit}
	for range 40 {
		ex.results = append(ex.results, executor.RoundResult{Ending: executor.EndFinish, Structured: json.RawMessage(`{"verdict":"approve","findings":[]}`)})
	}
	res, err := review.NewExternal(ex, ex.Describe(), 4).Review(context.Background(), in, env)
	return ex, res, err
}

func promiseParts(t *testing.T, _ *reviewWorld) {
	const limit = 36000
	in, env := partsInput(t, 0)
	ex, _, err := externalRun(in, env, t, limit)
	if err != nil || ex.starts < 3 {
		t.Fatalf("expected at least three parts: starts=%d err=%v", ex.starts, err)
	}
	source := material(t, in).PartsSource
	at := 0
	for k := 1; k <= ex.starts; k++ {
		part, err := os.ReadFile(filepath.Join(env.dir, "executor-review", fmt.Sprintf("review-1-part-%d.txt", k)))
		if err != nil {
			t.Fatal(err)
		}
		brief := ex.tasks[k-1].Brief
		if !strings.Contains(brief.Dynamic, string(part)) || len(brief.Stable)+len(brief.Dynamic) > limit {
			t.Fatalf("session %d did not get part %d within the ceiling", k, k)
		}
		n := min(len(part), len(source)-at)
		for n > 0 && !strings.HasSuffix(string(part), source[at:at+n]) {
			n--
		}
		if n < 100 {
			t.Fatalf("part %d does not continue the source at byte %d", k, at)
		}
		at += n
	}
	if at != len(source) {
		t.Fatalf("parts carry %d of %d source bytes", at, len(source))
	}
}

func promiseRoom(t *testing.T, _ *reviewWorld) {
	in, env := partsInput(t, 0)
	ex, _, err := externalRun(in, env, t, 36000)
	if err != nil {
		t.Fatal(err)
	}
	source := material(t, in).PartsSource
	part, err := os.ReadFile(filepath.Join(env.dir, "executor-review", "review-1-part-1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	slice := min(len(part), len(source))
	for slice > 0 && !strings.HasSuffix(string(part), source[:slice]) {
		slice--
	}
	mandatory := len(ex.tasks[0].Brief.Stable) + len(ex.tasks[0].Brief.Dynamic) - slice
	for _, c := range []struct {
		room int
		fits bool
	}{{5700, false}, {6400, true}} {
		in, env := partsInput(t, 0)
		ex, _, err := externalRun(in, env, t, mandatory+c.room)
		se, stopped := sys.AsError(err)
		if c.fits && (err != nil || ex.starts < 2) || !c.fits && (!stopped || se.Reason != "context_budget_exceeded" || ex.starts != 0) {
			t.Fatalf("room %d: starts=%d err=%v", c.room, ex.starts, err)
		}
	}
}

func promiseGenerated(t *testing.T, _ *reviewWorld) {
	const gen = "sh gen.sh"
	marked := func(lines, size int) string {
		out := strings.Repeat("// head\n", lines-1) + "// Code generated by " + gen + " DO NOT EDIT.\n"
		for len(out) < size {
			out += "generated-line-0123456789\n"
		}
		return out
	}
	extra := []byte(strings.Repeat("extra-payload-0123456789\n", 1400))
	runCase := func(name string, start map[string]string, body string, configure func(*review.Commands)) (review.Input, *specEnv, *specExecutor, error) {
		in, env := makeRepoInput(t, "p", "# G\n\nSlug: p\nModel: not applicable — g\n", plainFeature, start, map[string][]byte{"gen.txt": []byte(body), "extra.txt": extra}, nil)
		in.FullContext = true
		configure(&in.Evidence.Commands)
		ex, _, err := externalRun(in, env, t, 36000)
		return in, env, ex, err
	}
	script := map[string]string{"gen.sh": "printf 'fresh\\n' > gen.txt\n"}
	asFix := func(c *review.Commands) { c.Fix = []string{gen} }
	asCheck := func(c *review.Commands) { c.Checks = []project.Check{{Name: "g", Run: gen}} }
	asAcceptance := func(c *review.Commands) { c.Acceptance = gen }
	for name, c := range map[string]struct {
		start     map[string]string
		body      string
		configure func(*review.Commands)
		blocked   bool
	}{
		"fix":        {script, marked(1, 7000), asFix, true},
		"check":      {script, marked(1, 7000), asCheck, true},
		"acceptance": {script, marked(1, 7000), asAcceptance, true},
		"fifth line": {script, marked(5, 7000), asFix, true},
		"sixth line": {script, marked(6, 7000), asFix, false},
		"small":      {script, marked(1, 4000), asFix, false},
		"changed":    {map[string]string{"gen.sh": script["gen.sh"], "gen.txt": "old\n"}, marked(1, 7000), asFix, true},
	} {
		in, _, ex, err := runCase(name, c.start, c.body, c.configure)
		se, stopped := sys.AsError(err)
		if c.blocked && (!stopped || se.Reason != "review_blocked" || ex.starts != 0) || !c.blocked && (err != nil || ex.starts == 0) {
			t.Fatalf("%s: starts=%d err=%v", name, ex.starts, err)
		}
		kept, err := os.ReadFile(filepath.Join(in.Candidate.Root, "gen.txt"))
		if err != nil || string(kept) != c.body {
			t.Fatalf("%s: the checkout was regenerated in place", name)
		}
	}
}

func promiseVerifyFirst(t *testing.T, w *reviewWorld) {
	home := t.TempDir()
	creds := filepath.Join(home, ".kogen", "credentials")
	if err := os.MkdirAll(creds, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(home, ".kogen"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFileMode(t, filepath.Join(creds, "chatgpt.json"), []byte(mustJSON(t, map[string]any{
		"access_token": "fake-access-token", "refresh_token": "fake-refresh-token", "client_id": "oaiapp_fake",
		"expires_at": time.Now().Add(24 * time.Hour).Unix(), "scope": "openid", "email": "spec@example.invalid",
	})), 0o600)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	runGit(t, root, "init", "-q", "-b", "main")
	writeText(t, filepath.Join(root, "app.txt"), "base\n")
	writeText(t, filepath.Join(root, ".kogen/intents/tiny/intent.md"), "# Tiny\n\nSlug: tiny\nModel: not applicable — tiny\n")
	writeText(t, filepath.Join(root, ".kogen/intents/tiny/acceptance.feature"), "Feature: Tiny\n")
	writeText(t, filepath.Join(root, ".kogen/project.yaml"), "version: 1\ncommands:\n  setup: []\n  fix: []\n  checks:\n    - name: ok\n      run: 'sleep 1'\n  acceptance:\n    run: 'echo {} > \"$KOGEN_ACCEPTANCE_REPORT\"'\n    steps_dir: features/steps\n")
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "start")
	start := runGit(t, root, "rev-parse", "HEAD")
	writeText(t, filepath.Join(root, "app.txt"), "candidate\n")
	tmp := t.TempDir()
	var mu sync.Mutex
	var seen []int
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		_, _ = io.ReadAll(req.Body)
		var found []string
		filepath.WalkDir(tmp, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Name() == "initial-verification.json" {
				found = append(found, p)
			}
			return nil
		})
		mu.Lock()
		seen = append(seen, len(found))
		mu.Unlock()
		rw.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	runCLI(t, w.bin, []string{"HOME=" + home, "TMPDIR=" + tmp, "KOGEN_PROVIDER_URL=" + srv.URL}, "-root", root, "-start", start, "-slug", "tiny", "-model", "m")
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 || seen[0] != 1 {
		t.Fatalf("provider requests saw initial verification %v (%s)", seen, strconv.Itoa(len(seen)))
	}
}
