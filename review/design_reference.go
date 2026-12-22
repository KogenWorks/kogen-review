package review

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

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

// designReference is one explicit design-reference declaration of the approved Intent.
type designReference struct {
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Governs string `json:"governs"`
	Capture string `json:"capture"`
}

const designReferenceFence = "```kogen-design-reference"

// captureMismatchPrefix opens the refusal of a row whose capture hash or tree is not the kept
// capture's. The reviewer needs the named capture, so cappedProblems keeps these whole.
const captureMismatchPrefix = "comparison row does not match the kept capture: "

// designReferenceDeclarations are the entries the approved Intent text declares in top-level
// kogen-design-reference fenced blocks, in declaration order. Blocks nested inside outer fences,
// unclosed blocks, and blocks that are not a JSON array of objects with string fields file,
// sha256, governs, and capture (file non-blank) declare nothing.
func designReferenceDeclarations(text string) []designReference {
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
					block = append(block, designReference{File: file, SHA256: sha, Governs: governs, Capture: capture})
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
	b.WriteString("For each kogen-design-reference entry, open both the reference file and the kept acceptance capture of the same name with view_image, judge the built screen against governs, and submit a comparison row in submit_review's design_references (file, reference_sha256, capture_sha256, capture_tree, same, differences).\n")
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
// entry declared in the approved Intent. On non-approve verdicts, Intents without declarations and
// a candidate that is not the tree of the pass under review (evaluate verifies it and returns the
// new captures), it returns nil, nil, nil.
func (r *run) designReferences(args map[string]any, verdict string, input []any) ([]DesignReference, []string, error) {
	if verdict != "approve" {
		return nil, nil, nil
	}
	decls := designReferenceDeclarations(r.in.Intent.Text)
	if len(decls) == 0 {
		return nil, nil, nil
	}
	currentTree, err := candidateTree(r.in.Candidate)
	if err != nil {
		return nil, nil, err
	}
	if currentTree != r.pass.Tree {
		return nil, nil, nil
	}

	const shapeText = "design_references must be a JSON array of objects with file, reference_sha256, capture_sha256, capture_tree, same (yes or no) and differences (array of plain sentences)"
	var problems []string
	byFile := map[string]DesignReference{}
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

	var retained []DesignReference
	for _, d := range decls {
		key := cleanRefKey(d.File)
		row, ok := byFile[key]
		if !ok {
			problems = append(problems, fmt.Sprintf("design reference %q has no comparison row: open both the reference file and the kept acceptance capture with view_image and submit a comparison row in design_references", d.File))
			continue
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
		return nil, problems, nil
	}
	return retained, nil, nil
}
