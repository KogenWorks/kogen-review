package review

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KogenAI/kogen-coordinator/git"
	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-verification/verify"
)

func TestDesignReferenceDeclarations(t *testing.T) {
	t.Parallel()
	const one = "```kogen-design-reference\n" +
		`[{"file":"a.png","sha256":"abc123","governs":"Primary layout","capture":"a.png"}]` + "\n```"
	const two = "```kogen-design-reference\n" +
		`[{"file":"b.png","sha256":"def456","governs":"Secondary layout","capture":"b.png"}]` + "\n```"

	for _, tc := range []struct {
		name string
		text string
		want int
	}{
		{"single top-level block", one, 1},
		{"two top-level blocks", one + "\n\nProse\n\n" + two, 2},
		{"nested in tilde fence", "~~~markdown\n" + one + "\n~~~", 0},
		{"nested in four-backtick fence", "````markdown\n" + one + "\n````", 0},
		{"unclosed fence", "```kogen-design-reference\n[{\"file\":\"a.png\",\"sha256\":\"abc\",\"governs\":\"x\",\"capture\":\"a.png\"}]", 0},
		{"malformed json", "```kogen-design-reference\n{not json}\n```", 0},
		{"missing field", "```kogen-design-reference\n[{\"file\":\"a.png\",\"sha256\":\"abc\",\"governs\":\"x\"}]\n```", 0},
		{"non-string field", "```kogen-design-reference\n[{\"file\":\"a.png\",\"sha256\":123,\"governs\":\"x\",\"capture\":\"a.png\"}]\n```", 0},
		{"blank file", "```kogen-design-reference\n[{\"file\":\"  \",\"sha256\":\"abc\",\"governs\":\"x\",\"capture\":\"a.png\"}]\n```", 0},
		{"malformed block ignored while valid block kept", "```kogen-design-reference\n[{\"file\":\"\"}]\n```\n\n" + one, 1},
		{"no block", "Plain intent prose.", 0},
		{"plain string as accepted_differences", strings.Replace(one, `}]`, `,"accepted_differences":"Narrower."}]`, 1), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := designReferenceDeclarations(tc.text)
			if len(got) != tc.want {
				t.Errorf("got %d declarations, want %d", len(got), tc.want)
			}
		})
	}
}

func TestDesignReferenceAcceptedDifferences(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, field   string
		want          []acceptedDifference
		wantMalformed bool
	}{
		{"absent", "", nil, false},
		{"objects with decision", `,"accepted_differences":[{"difference":"One.","decision":"dec-1"},{"difference":"Two.","decision":"dec-2"}]`, []acceptedDifference{{Difference: "One.", Decision: "dec-1"}, {Difference: "Two.", Decision: "dec-2"}}, false},
		{"prose request rejected", `,"accepted_differences":[{"difference":"One.","request":"leave as today"}]`, nil, true},
		{"missing decision rejected", `,"accepted_differences":[{"difference":"One."}]`, nil, true},
		{"blank decision rejected", `,"accepted_differences":[{"difference":"One.","decision":" "}]`, nil, true},
		{"extra field rejected", `,"accepted_differences":[{"difference":"One.","decision":"dec-1","why":"x"}]`, nil, true},
		{"plain string", `,"accepted_differences":"One."`, nil, true},
		{"strings", `,"accepted_differences":["One."]`, nil, true},
		{"one element of another form", `,"accepted_differences":[{"difference":"One.","decision":"dec-1"},"Two."]`, nil, true},
		{"null element", `,"accepted_differences":[{"difference":"One.","decision":"dec-1"},null]`, nil, true},
		{"non-string difference", `,"accepted_differences":[{"difference":1,"decision":"dec-1"}]`, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := designReferenceDeclarations("```kogen-design-reference\n" +
				`[{"file":"a.png","sha256":"abc","governs":"x","capture":"a.png"` + tc.field + `}]` + "\n```\n")
			if len(got) != 1 || !slices.Equal(got[0].Accepted, tc.want) || got[0].AcceptedMalformed != tc.wantMalformed {
				t.Errorf("got %+v, want one declaration accepting %+v malformed=%v", got, tc.want, tc.wantMalformed)
			}
		})
	}
}

func setupDesignRefCandidate(t *testing.T, intentText string, acc *verify.Acceptance) (Input, string) {
	t.Helper()
	root := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.test",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.test",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		)
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, b, err)
		}
		return strings.TrimSpace(string(b))
	}
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("init", "-q")
	write(".gitignore", ".kogen/local/\n")
	write(".kogen/intents/design/acceptance.feature", "Feature: Screen\n  Scenario: Render\n    Then it renders\n")
	write("app.txt", "start\n")
	runGit("add", "-A")
	runGit("commit", "-qm", "start")
	start := runGit("rev-parse", "HEAD")
	write("app.txt", "candidate\n")
	write(reviewKnowledgePath, "# Knowledge for the Review phase\n\n## Accepted omissions\n\n### Narrower header padding (accepted decision dec-header-pad)\n### Proposed change (proposed decision dec-proposed)\n")
	repo := git.New(root, nil)
	tree, err := repo.Tree(start, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acc != nil && acc.Captures != nil {
		for i := range acc.Captures.Kept {
			if acc.Captures.Kept[i].Tree == "$TREE" {
				acc.Captures.Kept[i].Tree = tree
			}
		}
	}
	in := Input{
		Candidate: Candidate{Root: root, Repo: repo, Start: start, Tree: tree},
		Intent:    Intent{Slug: "design", Text: intentText, Role: project.Role{Provider: "chatgpt", Model: "test-model", Effort: "medium"}},
		Evidence:  Evidence{Pass: verify.Pass{N: 1, Clean: true, Green: true, Tree: tree, Acceptance: acc}},
		Number:    1,
		Run:       Run{ID: "run-1", Dir: filepath.Join(root, ".kogen/local/runs/run-1")},
	}
	return in, tree
}

func TestDesignReferenceMaterialGuidance(t *testing.T) {
	t.Parallel()
	const refBlock = "\n```kogen-design-reference\n" +
		`[{"file":"design/a.png","sha256":"refhash","governs":"Header layout","capture":"a.png"}]` + "\n```\n"

	acc := &verify.Acceptance{
		Status: 0,
		Captures: &verify.AcceptanceCaptures{
			Kept: []verify.KeptCapture{{
				Name:   "a.png",
				Path:   ".kogen/local/runs/run-1/captures/a.png",
				SHA256: "caphash",
				Size:   42,
				Tree:   "$TREE",
			}},
		},
	}
	withBlock, tree := setupDesignRefCandidate(t, "# Intent\n"+refBlock, acc)
	mWith, err := MaterialOf(withBlock)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"compare them part by part",
		"omissions section of " + reviewKnowledgePath + " whose recorded text authorizes that visual difference on that picture",
		"An approve verdict that lists any other difference is refused.\n",
		"view_image",
		"governs",
		"design_references",
		"a.png",
		".kogen/local/runs/run-1/captures/a.png",
		"caphash",
		tree,
	} {
		if !strings.Contains(mWith.Authority, want) {
			t.Errorf("MaterialOf authority missing %q:\n%s", want, mWith.Authority)
		}
	}
	if strings.Contains(mWith.Authority, "omissions or decisions") {
		t.Errorf("MaterialOf authority still mentions omissions or decisions:\n%s", mWith.Authority)
	}

	withoutBlock, _ := setupDesignRefCandidate(t, "# Intent\nNo references.\n", acc)
	mWithout, err := MaterialOf(withoutBlock)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mWithout.Authority, "design_references") || strings.Contains(mWithout.Authority, "Kept acceptance captures") {
		t.Errorf("MaterialOf authority without block unexpectedly mentions design references:\n%s", mWithout.Authority)
	}
}

type noopEnv struct{ Env }

func (noopEnv) Unread([]any) ([]string, error) { return nil, nil }

func viewImageInput(paths ...string) []any {
	var out []any
	for i, p := range paths {
		args, _ := json.Marshal(map[string]string{"path": p})
		id := "img-" + string(rune('a'+i))
		out = append(out,
			map[string]any{"type": "function_call", "name": "view_image", "call_id": id, "arguments": string(args)},
			map[string]any{"type": "function_call_output", "call_id": id, "output": []any{map[string]any{"type": "input_image"}}},
		)
	}
	return out
}

func TestDesignReferenceValidation(t *testing.T) {
	t.Parallel()
	const (
		refFile = "design/a.png"
		refSHA  = "1111111111111111111111111111111111111111111111111111111111111111"
		capPath = ".kogen/local/runs/run-1/captures/a.png"
		capSHA  = "2222222222222222222222222222222222222222222222222222222222222222"
	)
	intentText := "# Screen\n\n```kogen-design-reference\n" +
		`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png"}]` + "\n```\n"

	for _, tc := range []struct {
		name        string
		intent      string
		acc         *verify.Acceptance
		args        func(tree string) map[string]any
		input       []any
		wantAccept  bool
		wantContain string
	}{
		{
			name:   "same yes with empty differences accepted",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:      viewImageInput(refFile, capPath),
			wantAccept: true,
		},
		{
			name: "same no with difference accepted and retained",
			intent: "# Screen\n\n```kogen-design-reference\n" +
				`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png",` +
				`"accepted_differences":[{"difference":"Header padding is narrower.","decision":"dec-header-pad"}]}]` + "\n```\n",
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "no", "differences": []any{"Header padding is narrower."},
					}},
				}
			},
			input:      viewImageInput(refFile, capPath),
			wantAccept: true,
		},
		{
			name: "same no with unverified decision id refused",
			intent: "# Screen\n\n```kogen-design-reference\n" +
				`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png",` +
				`"accepted_differences":[{"difference":"Header padding is narrower.","decision":"dec-proposed"}]}]` + "\n```\n",
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "no", "differences": []any{"Header padding is narrower."},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: "dec-proposed",
		},
		{
			name:   "missing comparison row refused naming entry",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args:        func(string) map[string]any { return map[string]any{"verdict": "approve", "findings": []any{}} },
			input:       viewImageInput(refFile, capPath),
			wantContain: refFile,
		},
		{
			name:   "missing kept capture refused naming entry",
			intent: intentText,
			acc:    &verify.Acceptance{},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: "no kept acceptance capture",
		},
		{
			name:   "stale capture tree refused naming entry",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "old-tree"},
			}}},
			args: func(string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": "old-tree",
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: "stale",
		},
		{
			name:   "reference hash mismatch refused naming entry",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": "deadbeef", "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: "reference_sha256",
		},
		{
			name:   "capture hash mismatch refused naming entry",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": "deadbeef", "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: "capture_sha256",
		},
		{
			name:   "same yes with non-empty differences refused",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{"Unexpected note."},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: `differences must be empty when same is "yes"`,
		},
		{
			name:   "same no with empty differences refused",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "no", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile, capPath),
			wantContain: `at least one non-empty difference when same is "no"`,
		},
		{
			name:   "native view_image not opened for capture refused",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input:       viewImageInput(refFile),
			wantContain: "was not opened with view_image",
		},
		{
			name:   "native view_image text error output does not count as opened",
			intent: intentText,
			acc: &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
				{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
			}}},
			args: func(tree string) map[string]any {
				return map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "yes", "differences": []any{},
					}},
				}
			},
			input: []any{
				map[string]any{"type": "function_call", "name": "view_image", "call_id": "img-1", "arguments": `{"path":"` + refFile + `"}`},
				map[string]any{"type": "function_call_output", "call_id": "img-1", "output": "error: not a png"},
				map[string]any{"type": "function_call", "name": "view_image", "call_id": "img-2", "arguments": `{"path":"` + capPath + `"}`},
				map[string]any{"type": "function_call_output", "call_id": "img-2", "output": []any{map[string]any{"type": "input_image"}}},
			},
			wantContain: "was not opened with view_image",
		},
		{
			name:   "changes verdict does not require comparison rows",
			intent: intentText,
			acc:    &verify.Acceptance{},
			args: func(string) map[string]any {
				return map[string]any{
					"verdict":       "changes",
					"cannot_repair": "app.txt is protected",
					"findings": []any{map[string]any{
						"path": "app.txt", "line": int64(1), "severity": "blocking", "message": "broken; app.txt is protected",
					}},
				}
			},
			wantAccept: true,
		},
		{
			name:       "intent without design reference block unchanged",
			intent:     "# Screen\nNo design reference.\n",
			acc:        &verify.Acceptance{},
			args:       func(string) map[string]any { return map[string]any{"verdict": "approve", "findings": []any{}} },
			wantAccept: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in, tree := setupDesignRefCandidate(t, tc.intent, tc.acc)
			v, problems, err := Validate(in, noopEnv{}, tc.args(tree), tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantAccept {
				if v == nil || len(problems) > 0 {
					t.Fatalf("got refused (%v), want accepted", problems)
				}
				if strings.Contains(tc.intent, "kogen-design-reference") && v.Verdict == "approve" {
					if len(v.DesignReferences) != 1 || v.DesignReferences[0].File != refFile {
						t.Errorf("got DesignReferences %+v, want 1 row for %q", v.DesignReferences, refFile)
					}
				} else if len(v.DesignReferences) != 0 {
					t.Errorf("got DesignReferences %+v, want empty", v.DesignReferences)
				}
				return
			}
			if v != nil {
				t.Fatalf("got accepted verdict %+v, want refusal naming %q", v, tc.wantContain)
			}
			joined := strings.Join(problems, "\n")
			if !strings.Contains(joined, refFile) || !strings.Contains(joined, tc.wantContain) {
				t.Errorf("got problems %q, want both %q and %q", joined, refFile, tc.wantContain)
			}
		})
	}
}

type failOnPrepareEnv struct {
	Env
	t *testing.T
}

func (e failOnPrepareEnv) Progress(string)      {}
func (e failOnPrepareEnv) Event(map[string]any) {}
func (e failOnPrepareEnv) Prepare(string, MaterialSet, project.Role, string, []any, []any) ([]any, error) {
	e.t.Fatal("Prepare must not be called when profile cannot deliver images")
	return nil, nil
}
func (e failOnPrepareEnv) Request(context.Context, Request) (*provider.Response, []any, error) {
	e.t.Fatal("Request must not be called when profile cannot deliver images")
	return nil, nil, nil
}

func TestDesignReferenceNativeImageGate(t *testing.T) {
	t.Parallel()
	const intentText = "# Screen\n\n```kogen-design-reference\n" +
		`[{"file":"a.png","sha256":"abc","governs":"Layout","capture":"a.png"}]` + "\n```\n"

	var unsupported *provider.Profile
	for i := range provider.Profiles().Profiles {
		p := provider.Profiles().Profiles[i]
		if p.Settings.Images == "unsupported" {
			unsupported = &p
			break
		}
	}
	if unsupported == nil {
		// Still verify the gate allows unknown/supported profiles.
		if err := designReferenceImageGateNative(intentText, project.Role{Provider: "chatgpt", Model: "unknown-model"}); err != nil {
			t.Fatalf("got error %v for unknown profile, want nil", err)
		}
		return
	}
	in, _ := setupDesignRefCandidate(t, intentText, &verify.Acceptance{})
	in.Intent.Role = project.Role{Provider: unsupported.Provider, Model: unsupported.Model, Effort: "medium"}
	res, err := (Independent{}).Review(context.Background(), in, failOnPrepareEnv{t: t})
	if res.Record.Verdict != "" {
		t.Errorf("got verdict %q, want empty", res.Record.Verdict)
	}
	se, ok := sys.AsError(err)
	if !ok {
		t.Fatalf("got err %v, want *sys.Error", err)
	}
	if se.Class != "candidate" || se.Reason != "review_images_unsupported" {
		t.Errorf("got stop %s/%s, want candidate/review_images_unsupported", se.Class, se.Reason)
	}
	if !strings.Contains(se.Detail, unsupported.ID) || !strings.Contains(se.Detail, "kogen-design-reference") {
		t.Errorf("got detail %q, want profile ID %q and kogen-design-reference", se.Detail, unsupported.ID)
	}
	// Without a kogen-design-reference block, the gate does not stop.
	if err := designReferenceImageGateNative("No references.", in.Intent.Role); err != nil {
		t.Errorf("got error %v without design-reference block, want nil", err)
	}
}

const reviewOmissionsKnowledgeFixture = `# Knowledge for the Review phase

## Principles

### Match screens (accepted decision dec-principle)

## Owner decisions for this repository

### Keep screen renderers deterministic (accepted decision dec-repo-rule)

## Accepted decisions of product lumen

### Return 404 on unknown item (accepted decision dec-product-api)
### Keep compact alerts layout (proposed decision dec-draft-alerts)

## Brand

### Brand dark surface palette (accepted decision brand-dark-palette)

## Retired omissions

### Old waiver (accepted decision dec-retired-sec)

## Superseded omissions

### Replaced waiver (accepted decision dec-superseded-sec)

## Rejected omissions

### Denied waiver (accepted decision dec-rejected-sec)

## Accepted omissions

### Omit Activity history section on Account overview (accepted decision dec-omit-activity)
The Activity history section is omitted until the server feed API ships.
### Use outlined bookmark icon in Detail header (accepted decision dec-outlined-bookmark, revision 1)
Use an outlined bookmark icon instead of filled.
### One status dot per day on Week schedule (confirmed decision dec-single-dot)
Show one green dot per day.
### Draft idea (proposed decision dec-proposed)
` + "```markdown\n### Fenced fake (accepted decision dec-in-fence)\n```\n" + `
# Top heading

### After top heading (accepted decision dec-after-h1)
`

func TestAcceptedReviewDecisionsOmissionsOnly(t *testing.T) {
	t.Parallel()
	const (
		refFile = "design/a.png"
		refSHA  = "1111111111111111111111111111111111111111111111111111111111111111"
		capPath = ".kogen/local/runs/run-1/captures/a.png"
		capSHA  = "2222222222222222222222222222222222222222222222222222222222222222"
	)
	runCase := func(t *testing.T, knowledge *string, decision string) (*Verdict, []string) {
		t.Helper()
		intent := "# Screen\n\n```kogen-design-reference\n" +
			`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png",` +
			`"accepted_differences":[{"difference":"Shows an omitted difference.","decision":"` + decision + `"}]}]` + "\n```\n"
		acc := &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
			{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
		}}}
		in, tree := setupDesignRefCandidate(t, intent, acc)
		kp := filepath.Join(in.Candidate.Root, filepath.FromSlash(reviewKnowledgePath))
		if knowledge == nil {
			if err := os.Remove(kp); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(kp, []byte(*knowledge), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		args := map[string]any{
			"verdict":  "approve",
			"findings": []any{},
			"design_references": []any{map[string]any{
				"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
				"same": "no", "differences": []any{"Shows an omitted difference."},
			}},
		}
		v, problems, err := Validate(in, noopEnv{}, args, viewImageInput(refFile, capPath))
		if err != nil {
			t.Fatal(err)
		}
		return v, problems
	}
	body := reviewOmissionsKnowledgeFixture
	for _, id := range []string{"dec-omit-activity", "dec-outlined-bookmark", "dec-single-dot"} {
		t.Run("accepts/"+id, func(t *testing.T) {
			t.Parallel()
			v, problems := runCase(t, &body, id)
			if v == nil || len(problems) > 0 || len(v.DesignReferences) != 1 {
				t.Fatalf("got v=%+v problems=%v, want accepted with 1 design reference", v, problems)
			}
		})
	}
	for _, id := range []string{
		"dec-principle",
		"dec-repo-rule",
		"dec-product-api",
		"dec-draft-alerts",
		"brand-dark-palette",
		"dec-retired-sec",
		"dec-superseded-sec",
		"dec-rejected-sec",
		"dec-proposed",
		"dec-in-fence",
		"dec-after-h1",
		"dec-missing",
		"Omit Activity history section on Account overview",
	} {
		t.Run("refuses/"+id, func(t *testing.T) {
			t.Parallel()
			v, problems := runCase(t, &body, id)
			if v != nil {
				t.Fatalf("got accepted for %q, want refusal", id)
			}
			got := strings.Join(problems, "\n")
			for _, want := range []string{unacceptedDifferencePrefix, refFile, id, "omissions section of " + reviewKnowledgePath} {
				if !strings.Contains(got, want) {
					t.Errorf("refusal missing %q: %q", want, got)
				}
			}
		})
	}
	t.Run("missing review.md refuses decision id", func(t *testing.T) {
		t.Parallel()
		v, problems := runCase(t, nil, "dec-omit-activity")
		if v != nil {
			t.Fatalf("got accepted without %s, want refusal", reviewKnowledgePath)
		}
		got := strings.Join(problems, "\n")
		if !strings.Contains(got, "dec-omit-activity") || !strings.Contains(got, reviewKnowledgePath) {
			t.Errorf("got %q, want decision id and %s", got, reviewKnowledgePath)
		}
	})
}

func TestDesignReferenceLegacyRefusalAndLazyRead(t *testing.T) {
	t.Parallel()
	const (
		refFile = "design/a.png"
		refSHA  = "1111111111111111111111111111111111111111111111111111111111111111"
		capPath = ".kogen/local/runs/run-1/captures/a.png"
		capSHA  = "2222222222222222222222222222222222222222222222222222222222222222"
	)
	t.Run("legacy and missing decision refusals name difference and what to record", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name, diff, raw string
		}{
			{"b1 legacy request field", "Title is truncated to one line.", `[{"difference":"Title is truncated to one line.","request":"leave everything else as it is today"}]`},
			{"b2 missing decision field", "Bottom row is clipped.", `[{"difference":"Bottom row is clipped."}]`},
			{"b3 blank decision field", "Control is shifted.", `[{"difference":"Control is shifted.","decision":" "}]`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				intent := "# Screen\n\n```kogen-design-reference\n" +
					`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png",` +
					`"accepted_differences":` + tc.raw + `}]` + "\n```\n"
				acc := &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
					{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
				}}}
				in, tree := setupDesignRefCandidate(t, intent, acc)
				args := map[string]any{
					"verdict":  "approve",
					"findings": []any{},
					"design_references": []any{map[string]any{
						"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
						"same": "no", "differences": []any{tc.diff},
					}},
				}
				v, problems, err := Validate(in, noopEnv{}, args, viewImageInput(refFile, capPath))
				if err != nil {
					t.Fatal(err)
				}
				if v != nil {
					t.Fatalf("got accepted, want refusal")
				}
				got := strings.Join(problems, "\n")
				for _, want := range []string{
					unacceptedDifferencePrefix,
					refFile,
					tc.diff,
					"decision ID",
					"omissions section of " + reviewKnowledgePath,
					"in the request",
				} {
					if !strings.Contains(got, want) {
						t.Errorf("refusal missing %q: %q", want, got)
					}
				}
			})
		}
	})
	t.Run("approve without differences does not read review.md", func(t *testing.T) {
		t.Parallel()
		intent := "# Screen\n\n```kogen-design-reference\n" +
			`[{"file":"` + refFile + `","sha256":"` + refSHA + `","governs":"Primary layout","capture":"a.png"}]` + "\n```\n"
		acc := &verify.Acceptance{Captures: &verify.AcceptanceCaptures{Kept: []verify.KeptCapture{
			{Name: "a.png", Path: capPath, SHA256: capSHA, Tree: "$TREE"},
		}}}
		in, tree := setupDesignRefCandidate(t, intent, acc)
		kp := filepath.Join(in.Candidate.Root, filepath.FromSlash(reviewKnowledgePath))
		if err := os.Remove(kp); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(kp, 0o755); err != nil {
			t.Fatal(err)
		}
		args := map[string]any{
			"verdict":  "approve",
			"findings": []any{},
			"design_references": []any{map[string]any{
				"file": refFile, "reference_sha256": refSHA, "capture_sha256": capSHA, "capture_tree": tree,
				"same": "yes", "differences": []any{},
			}},
		}
		v, problems, err := Validate(in, noopEnv{}, args, viewImageInput(refFile, capPath))
		if err != nil {
			t.Fatalf("unexpected error reading %s: %v", reviewKnowledgePath, err)
		}
		if v == nil || len(problems) > 0 || len(v.DesignReferences) != 1 {
			t.Fatalf("got v=%+v problems=%v, want accepted with 1 design reference", v, problems)
		}
	})
}
