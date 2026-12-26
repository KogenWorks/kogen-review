package review

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/KogenAI/kogen-coordinator/project"
	"github.com/KogenAI/kogen-executor/core"
	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
	"github.com/KogenAI/kogen-loop/tools"
	"github.com/KogenAI/kogen-verification/verify"
)

// DesignReference is one visual comparison row for a kogen-design-reference entry of the
// approved Intent.
type DesignReference struct {
	File            string   `json:"file"`
	ReferenceSHA256 string   `json:"reference_sha256"`
	CaptureSHA256   string   `json:"capture_sha256"`
	CaptureTree     string   `json:"capture_tree"`
	Same            string   `json:"same"`
	Differences     []string `json:"differences"`
}

// acceptedDifference is one validated entry of accepted_differences.
type acceptedDifference struct {
	Difference string
	Decision   string
}

// designReference is one explicit design-reference declaration of the approved Intent.
type designReference struct {
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Governs string `json:"governs"`
	Capture string `json:"capture"`
	// Accepted are the difference/decision pairs that the entry's accepted_differences names.
	Accepted []acceptedDifference `json:"-"`
	// AcceptedMalformed records a non-null accepted_differences value with an invalid or legacy shape.
	AcceptedMalformed bool `json:"-"`
}

const designReferenceFence = "```kogen-design-reference"

// screenReviewBlock is the part of the authority that only a screen review has.
const screenReviewBlock = "# Screen review\n" +
	"The verification pass you were given ran the acceptance scenarios and the checks and kept the captures. Judge the screen from the approved picture, the kept capture and the source. Run no acceptance scenario, no UI test, no simulator command and no full test suite. Cite the passed scenario or the source as evidence. After a repair, verification runs outside this review.\n\n"

// captureMismatchPrefix opens the refusal of a row whose capture hash or tree is not the kept
// capture's. The reviewer needs the named capture, so cappedProblems keeps these whole.
const captureMismatchPrefix = "comparison row does not match the kept capture: "

// unacceptedDifferencePrefix opens the refusal of a difference the entry does not accept. The
// reviewer needs every such difference, so cappedProblems keeps these whole.
const unacceptedDifferencePrefix = "comparison row lists a difference that is not accepted: "

// designReferenceDeclarations are the entries the approved Intent text declares in top-level
// kogen-design-reference fenced blocks, in declaration order. Blocks nested inside outer fences,
// unclosed blocks, and blocks that are not a JSON array of objects with string fields file,
// sha256, governs, and capture (file non-blank) declare nothing. The optional
// accepted_differences never affects whether an entry is declared (acceptedDifferences).
func designReferenceDeclarations(text string) []designReference {
	if IsRequestIntent(text) {
		return nil
	}
	var out []designReference
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fence := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if fence != "" {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if line != designReferenceFence {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
				run := len(trim) - len(strings.TrimLeft(trim, trim[:1]))
				fence = trim[:run]
			}
			continue
		}
		end := i + 1
		for end < len(lines) && lines[end] != "```" {
			end++
		}
		if end < len(lines) {
			var declared []map[string]any
			if err := json.Unmarshal([]byte(strings.Join(lines[i+1:end], "\n")), &declared); err == nil {
				var block []designReference
				valid := true
				for _, row := range declared {
					file, fOK := row["file"].(string)
					sha, sOK := row["sha256"].(string)
					governs, gOK := row["governs"].(string)
					capture, cOK := row["capture"].(string)
					if !fOK || !sOK || !gOK || !cOK || strings.TrimSpace(file) == "" {
						valid = false
						break
					}
					accepted, malformed := acceptedDifferences(row["accepted_differences"])
					block = append(block, designReference{File: file, SHA256: sha, Governs: governs, Capture: capture,
						Accepted: accepted, AcceptedMalformed: malformed})
				}
				if valid {
					out = append(out, block...)
				}
			}
		}
		i = end
	}
	return out
}

// acceptedDifferences parses an entry's accepted_differences, requiring an array of objects
// with exactly two non-blank string keys: difference and decision. Absent or null accepts nothing
// with malformed false. Any other shape accepts nothing with malformed true.
func acceptedDifferences(value any) ([]acceptedDifference, bool) {
	if value == nil {
		return nil, false
	}
	list, ok := value.([]any)
	if !ok {
		return nil, true
	}
	var out []acceptedDifference
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok || len(m) != 2 {
			return nil, true
		}
		difference, dOK := m["difference"].(string)
		decision, decOK := m["decision"].(string)
		if !dOK || !decOK || strings.TrimSpace(difference) == "" || strings.TrimSpace(decision) == "" {
			return nil, true
		}
		out = append(out, acceptedDifference{Difference: difference, Decision: strings.TrimSpace(decision)})
	}
	return out, false
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isDecisionIDToken(s string) bool {
	base, rev, hasRev := strings.Cut(s, "@")
	if base == "" {
		return false
	}
	if hasRev && !isASCIIDigits(rev) {
		return false
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func isRevisionClause(s string) bool {
	low := strings.ToLower(s)
	for _, prefix := range []string{"rev ", "revision "} {
		if rest, ok := strings.CutPrefix(low, prefix); ok {
			return isASCIIDigits(strings.TrimSpace(rest))
		}
	}
	return false
}

func parseOmissionDecisionID(heading string) (string, bool) {
	if !strings.HasSuffix(heading, ")") {
		return "", false
	}
	open := strings.LastIndex(heading, "(")
	if open <= 0 || strings.TrimSpace(heading[:open]) == "" {
		return "", false
	}
	parts := strings.Split(heading[open+1:len(heading)-1], ",")
	if len(parts) < 2 {
		return "", false
	}
	status := strings.ToLower(strings.TrimSpace(parts[len(parts)-1]))
	if status != "accepted decision" && status != "confirmed decision" {
		return "", false
	}
	id := strings.TrimSpace(parts[0])
	if !isDecisionIDToken(id) {
		return "", false
	}
	for _, mid := range parts[1 : len(parts)-1] {
		if !isRevisionClause(strings.TrimSpace(mid)) {
			return "", false
		}
	}
	return id, true
}

// acceptedReviewDecisions extracts accepted or confirmed decision IDs from active omissions
// level-2 sections of review knowledge markdown.
func acceptedReviewDecisions(text string) map[string]bool {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var ids map[string]bool
	inOmissions := false
	fence := ""
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			run := len(trim) - len(strings.TrimLeft(trim, trim[:1]))
			fence = trim[:run]
			continue
		}
		switch {
		case strings.HasPrefix(trim, "# "):
			inOmissions = false
		case strings.HasPrefix(trim, "## "):
			low := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trim, "## ")))
			inOmissions = strings.Contains(low, "omission") &&
				!strings.Contains(low, "retired") &&
				!strings.Contains(low, "superseded") &&
				!strings.Contains(low, "rejected")
		case strings.HasPrefix(trim, "### ") && inOmissions:
			title := strings.TrimSpace(strings.TrimPrefix(trim, "### "))
			if id, ok := parseOmissionDecisionID(title); ok {
				if ids == nil {
					ids = make(map[string]bool)
				}
				ids[id] = true
			}
		}
	}
	return ids
}

func readAcceptedReviewDecisions(root string) (map[string]bool, error) {
	data, err := os.ReadFile(filepath.Join(root, reviewKnowledgePath))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return acceptedReviewDecisions(string(data)), nil
}

// oneSpace is s without white space at its ends and with each run of white space as one space,
// the form in which differences are compared and shown.
func oneSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// designReferenceImageGateExternal stops External.Review before starting any executor session
// when the approved Intent declares any kogen-design-reference entry and the executor cannot
// deliver images for the review role.
func designReferenceImageGateExternal(intentText string, desc executor.Descriptor) error {
	if len(designReferenceDeclarations(intentText)) == 0 {
		return nil
	}
	caps, _ := desc.For(executor.RoleReview)
	if !caps.Images {
		return sys.Fail("candidate", "review_images_unsupported",
			fmt.Sprintf("review: executor %s cannot deliver images required by the kogen-design-reference block", desc.Name), 1)
	}
	return nil
}

// designReferenceImageGateNative stops Independent.Review before preparing or sending any
// request when the approved Intent declares any kogen-design-reference entry and the resolved
// provider profile reports Settings.Images == "unsupported".
func designReferenceImageGateNative(intentText string, role project.Role) error {
	if len(designReferenceDeclarations(intentText)) == 0 {
		return nil
	}
	if prof := provider.ResolveProfile(ProviderRole(role)); prof != nil && prof.Settings.Images == "unsupported" {
		return sys.Fail("candidate", "review_images_unsupported",
			fmt.Sprintf("review: profile %s cannot deliver images required by the kogen-design-reference block", prof.ID), 1)
	}
	return nil
}

// designReferenceMaterialGuidance returns concise instructions and the kept acceptance captures
// to append to MaterialOf's authority when the approved Intent declares any
// kogen-design-reference entry, or "" when it declares none.
func designReferenceMaterialGuidance(intentText string, acc *verify.Acceptance) string {
	if len(designReferenceDeclarations(intentText)) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("For each kogen-design-reference entry, open both the reference file and the kept acceptance capture of the same name with view_image and compare them part by part: every element, its place, size, spacing, colour, text weight and icon. Within governs, everything the reference shows is required, and an element the reference does not show is a difference. Submit a comparison row in submit_review's design_references (file, reference_sha256, capture_sha256, capture_tree, same, differences) and list every difference you see within governs. Do not list sample data (names, counts, dates), the device's own status bar, or content that neither picture shows. When the entry's accepted_differences names a difference, it authorizes that difference only when backed by a verified accepted decision ID from the omissions section of .kogen/local/knowledge/review.md whose recorded text authorizes that visual difference on that picture; write it with the exact words of its difference field. Every other difference is a defect, also when another sentence of the Intent or the existing code explains it: repair it, or submit changes with a blocking finding that names it. An approve verdict that lists any other difference is refused.\n")
	if acc != nil && acc.Captures != nil && len(acc.Captures.Kept) > 0 {
		b.WriteString("Kept acceptance captures:\n")
		for _, cap := range acc.Captures.Kept {
			fmt.Fprintf(&b, "- name: %s, path: %s, sha256: %s, tree: %s\n", cap.Name, cap.Path, cap.SHA256, cap.Tree)
		}
	} else {
		b.WriteString("Kept acceptance captures: none.\n")
	}
	b.WriteString("\n")
	return b.String()
}

// screenReviewGuidance returns screenReviewBlock for a screen review, or "" for every other
// review. A screen review is one whose approved Intent declares a kogen-design-reference entry
// and whose checkout at root holds scripts/screen as a regular file with an execute bit, tracked
// or not.
func screenReviewGuidance(intentText, root string) (string, error) {
	if len(designReferenceDeclarations(intentText)) == 0 {
		return "", nil
	}
	info, err := os.Lstat(filepath.Join(root, "scripts", "screen"))
	// ENOTDIR is a checkout whose scripts is a file, so it holds no scripts/screen.
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", nil
	}
	return screenReviewBlock, nil
}

func cleanRefKey(path string) string {
	return filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
}

func normalizeRepoPath(root, p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	if filepath.IsAbs(p) {
		if root == "" {
			return "", false
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		p = rel
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// findKeptCapture matches a declared design reference against KeptCapture.Name by exact name
// first, then by basename.
func findKeptCapture(acc *verify.Acceptance, d designReference) (verify.KeptCapture, bool) {
	if acc == nil || acc.Captures == nil {
		return verify.KeptCapture{}, false
	}
	kept := acc.Captures.Kept
	for _, c := range kept {
		if c.Name == d.File || (d.Capture != "" && c.Name == d.Capture) {
			return c, true
		}
	}
	fileBase := pathBase(d.File)
	capBase := ""
	if d.Capture != "" {
		capBase = pathBase(d.Capture)
	}
	for _, c := range kept {
		nameBase := pathBase(c.Name)
		if c.Name == fileBase || nameBase == fileBase || (capBase != "" && (c.Name == capBase || nameBase == capBase)) {
			return c, true
		}
	}
	return verify.KeptCapture{}, false
}

// hasOpenedImage reports whether native Review successfully opened path with view_image
// (recorded in Session.OpenedImages or evidenced by a typed function_call_output in input).
func (r *run) hasOpenedImage(path string, input []any) bool {
	target, ok := normalizeRepoPath(r.in.Candidate.Root, path)
	if !ok {
		return false
	}
	if slices.Contains(r.sess.OpenedImages, target) {
		return true
	}
	// Fall back to scanning input for direct review.Validate calls or sessions saved without
	// OpenedImages.
	callIDs := map[string]bool{}
	for _, item := range input {
		m, _ := item.(map[string]any)
		if m["type"] != "function_call" || m["name"] != "view_image" {
			continue
		}
		rawArgs, _ := m["arguments"].(string)
		p, _ := tools.DecodeArguments(rawArgs)["path"].(string)
		norm, ok := normalizeRepoPath(r.in.Candidate.Root, p)
		if !ok || norm != target {
			continue
		}
		if id, _ := m["call_id"].(string); id != "" {
			callIDs[id] = true
		}
	}
	if len(callIDs) == 0 {
		return false
	}
	for _, item := range input {
		m, _ := item.(map[string]any)
		if m["type"] != "function_call_output" {
			continue
		}
		id, _ := m["call_id"].(string)
		if !callIDs[id] {
			continue
		}
		if parts, ok := m["output"].([]any); ok && len(parts) > 0 {
			return true
		}
	}
	return false
}

// captureBlock is the design-reference instruction and the kept captures of pass, appended to a
// text that returns that newly verified pass to the reviewer; "" without declarations.
func (r *run) captureBlock(pass verify.Pass) string {
	guidance := designReferenceMaterialGuidance(r.in.Intent.Text, pass.Acceptance)
	if guidance == "" {
		return ""
	}
	return "\n\n" + guidance
}

// captureMismatch is the refusal of a row whose field is not that of the kept capture.
func captureMismatch(file, field string, kept verify.KeptCapture) string {
	return fmt.Sprintf("%sdesign reference %q: %s does not match; the kept acceptance capture is path %s, sha256 %s, tree %s",
		captureMismatchPrefix, file, field, kept.Path, kept.SHA256, kept.Tree)
}

// designReferences validates submit_review's design_references against every kogen-design-reference
// entry declared in the approved Intent, and refuses every difference of any row that the row's
// entry does not accept. Besides the rows to record it returns the progress text of each accepted
// difference. On non-approve verdicts, Intents without declarations and a candidate that is not
// the tree of the pass under review (evaluate verifies it and returns the new captures), it returns
// nothing.
func (r *run) designReferences(args map[string]any, verdict string, input []any) (retained []DesignReference, accepted, problems []string, err error) {
	if verdict != "approve" {
		return nil, nil, nil, nil
	}
	decls := designReferenceDeclarations(r.in.Intent.Text)
	if len(decls) == 0 {
		return nil, nil, nil, nil
	}
	currentTree, err := candidateTree(r.in.Candidate)
	if err != nil {
		return nil, nil, nil, err
	}
	if currentTree != r.pass.Tree {
		return nil, nil, nil, nil
	}

	const shapeText = "design_references must be a JSON array of objects with file, reference_sha256, capture_sha256, capture_tree, same (yes or no) and differences (array of plain sentences)"
	byFile := map[string]DesignReference{}
	listed := map[string][]string{} // the differences of every row of a file
	rowInvalid := map[string]bool{}

	if raw, present := args["design_references"]; present && raw != nil {
		list, ok := raw.([]any)
		if !ok {
			problems = append(problems, shapeText)
		} else {
			for i, item := range list {
				m, _ := item.(map[string]any)
				if m == nil {
					problems = append(problems, fmt.Sprintf("design_references row %d: a row must be a JSON object; %s", i+1, shapeText))
					continue
				}
				file, fileOK := m["file"].(string)
				if !fileOK || strings.TrimSpace(file) == "" {
					problems = append(problems, fmt.Sprintf("design_references row %d: file must be a non-empty string; %s", i+1, shapeText))
					continue
				}
				key := cleanRefKey(file)
				refSHA, refOK := m["reference_sha256"].(string)
				capSHA, capOK := m["capture_sha256"].(string)
				capTree, treeOK := m["capture_tree"].(string)
				same, sameOK := m["same"].(string)
				diffRaw, diffPresent := m["differences"]

				var rowProbs []string
				if !refOK {
					rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: reference_sha256 must be a string", file))
				}
				if !capOK {
					rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: capture_sha256 must be a string", file))
				}
				if !treeOK {
					rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: capture_tree must be a string", file))
				}
				if !sameOK || (same != "yes" && same != "no") {
					rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: same must be \"yes\" or \"no\"", file))
				}
				var diffs []string
				diffList, diffOK := diffRaw.([]any)
				for _, d := range diffList {
					if s, ok := d.(string); ok && oneSpace(s) != "" {
						listed[key] = append(listed[key], oneSpace(s))
					}
				}
				if !diffPresent || !diffOK {
					rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: differences must be a JSON array of strings", file))
				} else {
					diffs = make([]string, 0, len(diffList))
					allStrings := true
					anyBlank := false
					for _, d := range diffList {
						s, ok := d.(string)
						if !ok {
							allStrings = false
							break
						}
						if strings.TrimSpace(s) == "" {
							anyBlank = true
						}
						diffs = append(diffs, s)
					}
					switch {
					case !allStrings:
						rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: differences must be a JSON array of strings", file))
					case same == "yes" && len(diffs) > 0:
						rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: differences must be empty when same is \"yes\"", file))
					case same == "no" && (len(diffs) == 0 || anyBlank):
						rowProbs = append(rowProbs, fmt.Sprintf("design reference %q: differences must list at least one non-empty difference when same is \"no\"", file))
					}
				}
				if len(rowProbs) > 0 {
					problems = append(problems, rowProbs...)
					rowInvalid[key] = true
				}
				if _, exists := byFile[key]; !exists {
					byFile[key] = DesignReference{
						File:            file,
						ReferenceSHA256: refSHA,
						CaptureSHA256:   capSHA,
						CaptureTree:     capTree,
						Same:            same,
						Differences:     core.NonNil(diffs),
					}
				}
			}
		}
	}

	var (
		decisionsLoaded bool
		decisions       map[string]bool
	)
	for _, d := range decls {
		key := cleanRefKey(d.File)
		row, ok := byFile[key]
		if !ok {
			problems = append(problems, fmt.Sprintf("design reference %q has no comparison row: open both the reference file and the kept acceptance capture with view_image and submit a comparison row in design_references", d.File))
			continue
		}
		for _, difference := range listed[key] {
			if d.AcceptedMalformed {
				problem := fmt.Sprintf("%sdesign reference %q: %q; repair it, or submit changes with a blocking finding that names it; accepted_differences is malformed or missing a valid decision ID — record an accepted Studio decision that authorizes it in the omissions section of %s and name its decision ID in the request",
					unacceptedDifferencePrefix, d.File, difference, reviewKnowledgePath)
				if !slices.Contains(problems, problem) {
					problems = append(problems, problem)
				}
				continue
			}
			var matched []acceptedDifference
			for _, a := range d.Accepted {
				if oneSpace(a.Difference) == difference {
					matched = append(matched, a)
				}
			}
			if len(matched) == 0 {
				problem := fmt.Sprintf("%sdesign reference %q: %q; repair it, or submit changes with a blocking finding that names it",
					unacceptedDifferencePrefix, d.File, difference)
				if !slices.Contains(problems, problem) {
					problems = append(problems, problem)
				}
				continue
			}
			if !decisionsLoaded {
				decisions, err = readAcceptedReviewDecisions(r.in.Candidate.Root)
				if err != nil {
					return nil, nil, nil, err
				}
				decisionsLoaded = true
			}
			if slices.ContainsFunc(matched, func(a acceptedDifference) bool { return decisions[a.Decision] }) {
				line := fmt.Sprintf("accepted difference from %s: %s", d.File, difference)
				if !slices.Contains(accepted, line) {
					accepted = append(accepted, line)
				}
				continue
			}
			problem := fmt.Sprintf("%sdesign reference %q: %q cites decision %q, which is not an accepted decision in the omissions section of %s; repair it, or submit changes with a blocking finding that names it, or record an accepted Studio decision that authorizes it and name its decision ID in the request",
				unacceptedDifferencePrefix, d.File, difference, matched[0].Decision, reviewKnowledgePath)
			if !slices.Contains(problems, problem) {
				problems = append(problems, problem)
			}
		}
		if !rowInvalid[key] {
			if strings.TrimSpace(d.SHA256) == "" || !strings.EqualFold(strings.TrimSpace(row.ReferenceSHA256), strings.TrimSpace(d.SHA256)) {
				problems = append(problems, fmt.Sprintf("design reference %q: reference_sha256 does not match the declared sha256", d.File))
			}
		}
		cap, found := findKeptCapture(r.pass.Acceptance, d)
		if !found {
			problems = append(problems, fmt.Sprintf("design reference %q: no kept acceptance capture matches %q", d.File, d.File))
			if !r.external && !r.hasOpenedImage(d.File, input) {
				problems = append(problems, fmt.Sprintf("design reference %q: reference file %q was not opened with view_image", d.File, d.File))
			}
			continue
		}
		if cap.Tree == "" || cap.Tree != currentTree {
			problems = append(problems, fmt.Sprintf("design reference %q: kept acceptance capture %q is stale for the current candidate tree %q", d.File, cap.Name, currentTree))
		} else if !rowInvalid[key] && strings.TrimSpace(row.CaptureTree) != cap.Tree {
			problems = append(problems, captureMismatch(d.File, "capture_tree", cap))
		}
		if !rowInvalid[key] && (strings.TrimSpace(cap.SHA256) == "" || !strings.EqualFold(strings.TrimSpace(row.CaptureSHA256), strings.TrimSpace(cap.SHA256))) {
			problems = append(problems, captureMismatch(d.File, "capture_sha256", cap))
		}
		if !r.external {
			if !r.hasOpenedImage(d.File, input) {
				problems = append(problems, fmt.Sprintf("design reference %q: reference file %q was not opened with view_image", d.File, d.File))
			}
			if cap.Path == "" || !r.hasOpenedImage(cap.Path, input) {
				problems = append(problems, fmt.Sprintf("design reference %q: kept acceptance capture %q was not opened with view_image", d.File, cap.Path))
			}
		}
		retained = append(retained, DesignReference{
			File:            d.File,
			ReferenceSHA256: row.ReferenceSHA256,
			CaptureSHA256:   row.CaptureSHA256,
			CaptureTree:     row.CaptureTree,
			Same:            row.Same,
			Differences:     core.NonNil(row.Differences),
		})
	}
	if len(problems) > 0 {
		return nil, nil, problems, nil
	}
	return retained, accepted, nil, nil
}
