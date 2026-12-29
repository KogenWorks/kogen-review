package review

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The reviewer's policy moved here from kogen-executor's agent package (K-PROMPT-MOVE) with its
// recorded bytes: testdata/prompts_golden.json and testdata/defs_golden.json are executor's
// entries for the reviewer, copied verbatim. They record the bytes reviewers have always
// received, so they change only deliberately; "go test ./... -update" rewrites them from the
// current output.

// writeGolden writes v as two-space-indented JSON with sorted object keys, unescaped HTML
// characters and one final newline (the goldens' format).
func writeGolden(t *testing.T, path string, v any) {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPromptsAreByteEqualToTheElixirFunctions compares the length and SHA-256 of the reviewer's
// instructions with what the Elixir function returned: the reviewer without the LimitRaises line
// and with the historical sentence, to keep the historical Elixir fixture unchanged.
func TestPromptsAreByteEqualToTheElixirFunctions(t *testing.T) {
	type entry struct {
		Bytes  int    `json:"bytes"`
		Sha256 string `json:"sha256"`
	}
	comparedText := func() string {
		text := strings.Replace(ReviewerInstructions(), "\n"+LimitRaises+"\n", "", 1)
		text = strings.Replace(text, "\n"+ProtectedEditsRule+"\n", "\n", 1)
		return strings.Replace(text, reviewerBatchParagraph, reviewerOldSentence, 1)
	}
	if *update {
		sum := sha256.Sum256([]byte(comparedText()))
		writeGolden(t, "testdata/prompts_golden.json", map[string]entry{"reviewer": {Bytes: len(comparedText()), Sha256: hex.EncodeToString(sum[:])}})
	}
	data, err := os.ReadFile("testdata/prompts_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]entry
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != 1 {
		t.Fatalf("golden has %d prompts, the reviewer has 1", len(want))
	}
	t.Run("reviewer", func(t *testing.T) {
		w, ok := want["reviewer"]
		if !ok {
			t.Fatal("no golden entry for reviewer")
		}
		text := comparedText()
		sum := sha256.Sum256([]byte(text))
		if len(text) != w.Bytes || hex.EncodeToString(sum[:]) != w.Sha256 {
			t.Errorf("reviewer: %d bytes sha256 %x, want %d bytes sha256 %s", len(text), sum, w.Bytes, w.Sha256)
		}
		if strings.Contains(text, "{{") {
			t.Error("reviewer has an unreplaced placeholder")
		}
	})
}

// TestDefinitionsMatchTheElixirDefinitions compares submit_review with testdata/defs_golden.json,
// as parsed values.
func TestDefinitionsMatchTheElixirDefinitions(t *testing.T) {
	if *update {
		var def any
		if err := json.Unmarshal(mustJSON(t, ReviewerToolDefinitions(SubmitReviewTool)[0]), &def); err != nil {
			t.Fatal(err)
		}
		writeGolden(t, "testdata/defs_golden.json", map[string]any{SubmitReviewTool: def})
	}
	data, err := os.ReadFile("testdata/defs_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != 1 {
		t.Fatalf("1 reviewer-owned name, golden has %d", len(want))
	}
	t.Run(SubmitReviewTool, func(t *testing.T) {
		var got any
		if err := json.Unmarshal(mustJSON(t, ReviewerToolDefinitions(SubmitReviewTool)[0]), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want[SubmitReviewTool]) {
			t.Errorf("definition differs\n got: %s\nwant: %s", mustJSON(t, got), mustJSON(t, want[SubmitReviewTool]))
		}
	})
}

func TestEveryDefinitionIsPlainJSON(t *testing.T) {
	// Provider requests encode []any and map[string]any only through their own encoder; a typed
	// slice or a struct in a definition would be encoded differently.
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				walk(path+"."+k, e)
			}
		case []any:
			for _, e := range x {
				walk(path+"[]", e)
			}
		case string, bool, int, int64, float64, nil:
		default:
			t.Errorf("%s is %T", path, v)
		}
	}
	walk(SubmitReviewTool, ReviewerToolDefinitions(SubmitReviewTool)[0])
}

func TestUnknownReviewerToolNamesPanic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("unknown tool did not panic")
		}
	}()
	ReviewerToolDefinitions("nope")
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const reviewerOldSentence = "Read other files only to fill a context gap, and batch independent lookups."
const reviewerBatchParagraph = "Read other files only to fill a context gap. Every request re-sends the whole conversation, so work in a few wide rounds, not one call per turn: issue all pinned-part reads and needed context lookups together in your first tool round; never re-read text already supplied inline or read earlier; then make related repairs together and run your focused probes (each requirement without evidence, stated limits, empty or zero values, error paths) in one combined shell command where possible. Code whose requirements all have evidence usually needs only three rounds: reads, one probe round, then submit_review. Add a round only when a result raises a new concern or a repair needs checking; after a repair, run the configured fixer and the focused tests together in one command. Never spend a round on a lone lookup or on re-confirming a result you already have."

// TestReviewerBatchPromptBytesAndToolSchema pins the batching paragraph and the reviewer's
// bytes. In kogen-executor it also hashed the source of agent/defs.go to keep the review schema
// unchanged; that file no longer holds the reviewer's schema, so the schema is pinned by its
// recorded definition instead (testdata/defs_golden.json, compared as exact bytes here).
func TestReviewerBatchPromptBytesAndToolSchema(t *testing.T) {
	text := ReviewerInstructions()
	if strings.Count(text, LimitRaises) != 1 {
		t.Fatal("reviewer must carry the limit rule once")
	}
	if strings.Count(text, RequirementsRule) != 1 {
		t.Fatal("reviewer must carry the requirements rule once")
	}
	if strings.Count(text, SharedTestSupportRule) != 1 {
		t.Fatal("reviewer must carry the shared test support rule once")
	}
	if strings.Count(text, ProbeInputsRule) != 1 {
		t.Fatal("reviewer must carry the probe inputs rule once")
	}
	if strings.Count(text, StaleRedundantRule) != 1 {
		t.Fatal("reviewer must carry the stale and redundant rule once")
	}
	if strings.Count(text, RefreshRule) != 1 {
		t.Fatal("reviewer must carry the refresh rule once")
	}
	text = strings.Replace(text, "\n"+StaleRedundantRule+"\n", "\n", 1)
	text = strings.Replace(text, "\n"+LimitRaises+"\n", "", 1)
	text = strings.Replace(text, "\n"+SharedTestSupportRule+"\n", "\n", 1)
	text = strings.Replace(text, "\n"+ProbeInputsRule+"\n", "\n", 1)
	text = strings.Replace(text, "\n"+RefreshRule+"\n", "\n", 1)
	text = strings.Replace(text, "\n"+ProtectedEditsRule+"\n", "\n", 1)
	if strings.Contains(text, reviewerOldSentence) || strings.Count(text, reviewerBatchParagraph) != 1 {
		t.Fatal("reviewer must replace exactly the old batching sentence")
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(text))); got != "83e0dd142afbbe2915e43a9854c9f82c1be8ab149ae8a27dd48bd5fb869d1489" {
		t.Fatalf("reviewer hash = %s", got)
	}
	data, err := os.ReadFile("testdata/defs_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded map[string]any
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	var got any
	if err := json.Unmarshal(mustJSON(t, ReviewerToolDefinitions(SubmitReviewTool)[0]), &got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mustJSON(t, got), mustJSON(t, recorded[SubmitReviewTool])) {
		t.Fatalf("review schema = %s", mustJSON(t, got))
	}
}

// TestRequirementsRuleNamesWhatAnAcceptanceRefContains pins the ref clause of the rule.
func TestRequirementsRuleNamesWhatAnAcceptanceRefContains(t *testing.T) {
	const want = "ref (for test, the test; for acceptance, the scenario's name exactly as written after Scenario: in acceptance.feature, or the text of a step that occurs in that one scenario only, never a driver test or test method name; for check, the configured check's name as shown in Check results of the final pass; for probe, the exact shell command; empty for none)"
	const old = "ref (the test or acceptance step, or the exact shell command of the probe; empty for none)"
	if !strings.Contains(RequirementsRule, want) || strings.Contains(RequirementsRule, old) {
		t.Fatal("RequirementsRule does not carry the new ref clause only")
	}
	if strings.Count(ReviewerInstructions(), want) != 1 || strings.Count(reviewTask, want) != 1 || strings.Count(reviewPartsTask, want) != 1 {
		t.Fatal("a review text does not carry the new ref clause exactly once")
	}
}

// Only native Review owns the shell history needed to resolve a recorded token.
func TestNativeReviewExplainsBothProbeCitations(t *testing.T) {
	const forms = "either the exact shell command (its latest run counts) or the whole token from the shell result's probe ref metadata as ref"
	if strings.Count(ReviewerInstructions(), forms) != 1 {
		t.Fatal("native Review does not explain both probe citation forms")
	}
	if strings.Contains(reviewTask, "probe ref metadata") || strings.Contains(reviewPartsTask, "probe ref metadata") {
		t.Fatal("external Review must not offer native probe references")
	}
}

// TestExternalReviewTaskCarriesTheRequirementsRule pins the external review task text in both its
// whole-source and parts forms.
func TestExternalReviewTaskCarriesTheRequirementsRule(t *testing.T) {
	const final = "Finish with the structured verdict: verdict approve or changes, findings {path, line, severity blocking|note, message} and requirements {requirement, evidence test|acceptance|check|probe|none, ref, met}. A changes verdict needs a blocking finding; an approve verdict has none."
	for name, task := range map[string]string{"reviewTask": reviewTask, "reviewPartsTask": reviewPartsTask} {
		if strings.Count(task, RequirementsRule) != 1 || !strings.Contains(task, LimitRaises+"\n"+RequirementsRule+"\n"+SharedTestSupportRule+"\n"+ProbeInputsRule+"\n"+unsupportedClaimsRule+"\n"+final) {
			t.Errorf("%s does not carry the requirements rule after the limit rule and the new final sentence", name)
		}
	}
}

// TestEveryReviewTextCarriesTheSilencingRuleBeforeTheLimitRule pins the rule on silenced checks:
// each review text carries both sentences once, as one line directly before the limit rule.
func TestEveryReviewTextCarriesTheSilencingRuleBeforeTheLimitRule(t *testing.T) {
	const first = "Repair what a check reports; never add a comment or annotation that silences a check, and never change a lint configuration, unless the approved Intent permits that exact rule and file."
	const second = "When the Intent permits one, check that the reason it gives is true for the code or configuration it covers; when it is false, remove the silence and repair the code, or report a blocking finding."
	for name, text := range map[string]string{"instructions": ReviewerInstructions(), "on_demand": Prompt(true), "reviewTask": reviewTask, "reviewPartsTask": reviewPartsTask} {
		for _, sentence := range []string{first, second} {
			if got := strings.Count(text, sentence); got != 1 {
				t.Errorf("%s: got %d copies, want 1 of %q", name, got, sentence)
			}
		}
		if !strings.Contains(text, "\n"+first+" "+second+"\nLimit raises:") {
			t.Errorf("%s: got no silencing line directly before the limit rule, want one", name)
		}
	}
}

func TestEveryReviewTextCarriesTheProtectedEditsRule(t *testing.T) {
	for name, text := range map[string]string{"instructions": ReviewerInstructions(), "on_demand": Prompt(true), "reviewTask": reviewTask, "reviewPartsTask": reviewPartsTask} {
		if got := strings.Count(text, ProtectedEditsRule); got != 1 {
			t.Errorf("%s: got %d copies of the protected edits rule, want 1", name, got)
		}
		if !strings.Contains(text, "\n"+ProtectedEditsRule+"\n"+SilencingRule+"\n") {
			t.Errorf("%s: got no protected edits rule directly before the silencing rule, want one", name)
		}
	}
}

// TestProbeInputsRuleKeepsProbesOutsideTheCandidateTree pins the probe-inputs rule: temporary
// probe inputs stay outside the candidate tree, a needed tracked test change is a real repair
// Kogen reverifies, and each review text carries the rule once.
func TestProbeInputsRuleKeepsProbesOutsideTheCandidateTree(t *testing.T) {
	for _, want := range []string{"outside the candidate tree", "reverify"} {
		if !strings.Contains(ProbeInputsRule, want) {
			t.Errorf("ProbeInputsRule lacks %q", want)
		}
	}
	for name, text := range map[string]string{"instructions": ReviewerInstructions(), "reviewTask": reviewTask, "reviewPartsTask": reviewPartsTask} {
		if strings.Count(text, ProbeInputsRule) != 1 {
			t.Errorf("%s carries the probe inputs rule %d times, want 1", name, strings.Count(text, ProbeInputsRule))
		}
	}
}

// TestReviewerRejectsUnjustifiedComplexity pins the simplicity rule: the reviewer must name
// unneeded settings, unused alternate paths and compatibility layers, keep justified current
// choices and genuine provider, platform or security needs, and check that deletions are complete.
func TestReviewerRejectsUnjustifiedComplexity(t *testing.T) {
	text := ReviewerInstructions()
	for _, want := range []string{
		"each concrete setting, flag or env var that makes a fixed rule configurable",
		"each alternate path nothing uses",
		"compatibility alias, fallback or migration layer",
		"A current choice the requirement states, or a genuine provider, platform or security need, stays.",
		"confirm no caller, doc or test still uses the removed form",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("reviewer prompt lacks %q", want)
		}
	}
}

// TestSharedTestSupportRuleNamesEveryManifest pins that the runtime-manifest clause of
// SharedTestSupportRule names every manifest that sharedTestSupportLine can list.
func TestSharedTestSupportRuleNamesEveryManifest(t *testing.T) {
	const marker = "Manifest needed at run time: a listed project manifest ("
	_, rest, ok := strings.Cut(SharedTestSupportRule, marker)
	if !ok {
		t.Fatalf("got no %q clause, want one", marker)
	}
	list, _, ok := strings.Cut(rest, ")")
	if !ok {
		t.Fatal("got unterminated manifest list, want closing ')'")
	}
	named := map[string]bool{}
	for _, item := range strings.Split(list, ",") {
		named[strings.TrimSpace(item)] = true
	}
	for name := range manifestNames {
		if !named[name] {
			t.Errorf("got manifest list %q, want %q named", list, name)
		}
	}
}
