//go:build spec

package spec_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
)

type gherkinStep struct {
	keyword string
	text    string
	line    int
	doc     string
	table   [][]string
}

type gherkinScenario struct {
	feature string
	file    string
	name    string
	line    int
	tags    []string
	steps   []gherkinStep
}

func parseFeatureFile(path string) ([]gherkinScenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	var featureName string
	var featureTags []string
	var pendingTags []string
	var bgSteps []gherkinStep
	type rawScenario struct {
		name     string
		line     int
		outline  bool
		tags     []string
		steps    []gherkinStep
		examples [][]string
	}
	var scenarios []rawScenario
	mode := "header"
	var cur *rawScenario
	var curSteps *[]gherkinStep
	var inDoc bool
	var docIndent int
	var docLines []string
	var inExamples bool

	flushDoc := func() {
		if curSteps != nil && len(*curSteps) > 0 {
			(*curSteps)[len(*curSteps)-1].doc = strings.Join(docLines, "\n")
		}
		inDoc = false
		docLines = nil
	}

	for idx, rawLine := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(rawLine)
		if inDoc {
			if trimmed == `"""` {
				flushDoc()
				continue
			}
			lineText := rawLine
			if len(lineText) >= docIndent && strings.TrimSpace(lineText[:docIndent]) == "" {
				lineText = lineText[docIndent:]
			} else {
				lineText = strings.TrimLeft(lineText, " \t")
			}
			docLines = append(docLines, lineText)
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == `"""` {
			if curSteps == nil || len(*curSteps) == 0 {
				return nil, fmt.Errorf("%s:%d: docstring without preceding step", path, lineNo)
			}
			inDoc = true
			docIndent = len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
			docLines = nil
			continue
		}
		if strings.HasPrefix(trimmed, "@") {
			for _, tok := range strings.Fields(trimmed) {
				if strings.HasPrefix(tok, "@") {
					pendingTags = append(pendingTags, tok)
				} else {
					return nil, fmt.Errorf("%s:%d: invalid tag token %q", path, lineNo, tok)
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "Feature:") {
			if featureName != "" {
				return nil, fmt.Errorf("%s:%d: duplicate Feature header", path, lineNo)
			}
			featureName = strings.TrimSpace(strings.TrimPrefix(trimmed, "Feature:"))
			featureTags = append([]string(nil), pendingTags...)
			pendingTags = nil
			mode = "feature"
			continue
		}
		if featureName == "" {
			return nil, fmt.Errorf("%s:%d: unexpected line before Feature: %q", path, lineNo, trimmed)
		}
		if strings.HasPrefix(trimmed, "Background:") {
			if len(scenarios) > 0 {
				return nil, fmt.Errorf("%s:%d: Background after Scenario", path, lineNo)
			}
			mode = "background"
			inExamples = false
			curSteps = &bgSteps
			pendingTags = nil
			continue
		}
		if strings.HasPrefix(trimmed, "Scenario Outline:") || strings.HasPrefix(trimmed, "Scenario:") {
			outline := strings.HasPrefix(trimmed, "Scenario Outline:")
			prefix := "Scenario:"
			if outline {
				prefix = "Scenario Outline:"
			}
			tags := append([]string(nil), featureTags...)
			tags = append(tags, pendingTags...)
			pendingTags = nil
			scenarios = append(scenarios, rawScenario{
				name:    strings.TrimSpace(strings.TrimPrefix(trimmed, prefix)),
				line:    lineNo,
				outline: outline,
				tags:    tags,
			})
			cur = &scenarios[len(scenarios)-1]
			curSteps = &cur.steps
			mode = "scenario"
			inExamples = false
			continue
		}
		if strings.HasPrefix(trimmed, "Examples:") {
			if cur == nil || !cur.outline {
				return nil, fmt.Errorf("%s:%d: Examples outside Scenario Outline", path, lineNo)
			}
			inExamples = true
			continue
		}
		if strings.HasPrefix(trimmed, "|") {
			cells := splitTableRow(trimmed)
			if inExamples {
				cur.examples = append(cur.examples, cells)
			} else if curSteps != nil && len(*curSteps) > 0 {
				(*curSteps)[len(*curSteps)-1].table = append((*curSteps)[len(*curSteps)-1].table, cells)
			} else {
				return nil, fmt.Errorf("%s:%d: table without preceding step", path, lineNo)
			}
			continue
		}
		kw, rest, ok := splitStepKeyword(trimmed)
		if ok {
			if curSteps == nil {
				return nil, fmt.Errorf("%s:%d: step outside Background or Scenario", path, lineNo)
			}
			inExamples = false
			*curSteps = append(*curSteps, gherkinStep{keyword: kw, text: rest, line: lineNo})
			continue
		}
		if mode == "feature" {
			continue
		}
		return nil, fmt.Errorf("%s:%d: unexpected line %q", path, lineNo, trimmed)
	}
	if inDoc {
		return nil, fmt.Errorf("%s: unterminated docstring", path)
	}
	if featureName == "" {
		return nil, fmt.Errorf("%s: missing Feature header", path)
	}
	var out []gherkinScenario
	for _, sc := range scenarios {
		if len(sc.steps) == 0 {
			return nil, fmt.Errorf("%s:%d: scenario %q has no steps", path, sc.line, sc.name)
		}
		hasThen := false
		for _, st := range sc.steps {
			if st.keyword == "Then" {
				hasThen = true
			}
		}
		if !hasThen {
			return nil, fmt.Errorf("%s:%d: scenario %q has no Then step", path, sc.line, sc.name)
		}
		if sc.outline {
			if len(sc.examples) < 2 {
				return nil, fmt.Errorf("%s:%d: Scenario Outline %q needs header and rows", path, sc.line, sc.name)
			}
			headers := sc.examples[0]
			for rowIdx, row := range sc.examples[1:] {
				if len(row) != len(headers) {
					return nil, fmt.Errorf("%s:%d: Examples row %d column count mismatch", path, sc.line, rowIdx+1)
				}
				vars := make(map[string]string, len(headers))
				for i, h := range headers {
					vars[h] = row[i]
				}
				steps := make([]gherkinStep, 0, len(bgSteps)+len(sc.steps))
				for _, st := range bgSteps {
					steps = append(steps, substituteStep(st, vars))
				}
				for _, st := range sc.steps {
					steps = append(steps, substituteStep(st, vars))
				}
				out = append(out, gherkinScenario{
					feature: featureName,
					file:    filepath.Base(path),
					name:    fmt.Sprintf("%s [%d]", substituteVars(sc.name, vars), rowIdx+1),
					line:    sc.line,
					tags:    sc.tags,
					steps:   steps,
				})
			}
			continue
		}
		steps := make([]gherkinStep, 0, len(bgSteps)+len(sc.steps))
		steps = append(steps, bgSteps...)
		steps = append(steps, sc.steps...)
		out = append(out, gherkinScenario{
			feature: featureName,
			file:    filepath.Base(path),
			name:    sc.name,
			line:    sc.line,
			tags:    sc.tags,
			steps:   steps,
		})
	}
	return out, nil
}

func splitStepKeyword(line string) (string, string, bool) {
	for _, kw := range []string{"Given ", "When ", "Then ", "And ", "But "} {
		if strings.HasPrefix(line, kw) {
			return strings.TrimSpace(kw), strings.TrimSpace(strings.TrimPrefix(line, kw)), true
		}
	}
	return "", "", false
}

func splitTableRow(line string) []string {
	s := strings.TrimPrefix(line, "|")
	s = strings.TrimSuffix(s, "|")
	raw := strings.Split(s, "|")
	out := make([]string, len(raw))
	for i, c := range raw {
		out[i] = strings.TrimSpace(c)
	}
	return out
}

func substituteVars(s string, vars map[string]string) string {
	for k, v := range vars {
		s = strings.ReplaceAll(s, "<"+k+">", v)
	}
	return s
}

func substituteStep(st gherkinStep, vars map[string]string) gherkinStep {
	st.text = substituteVars(st.text, vars)
	st.doc = substituteVars(st.doc, vars)
	if len(st.table) > 0 {
		tbl := make([][]string, len(st.table))
		for i, row := range st.table {
			nr := make([]string, len(row))
			for j, cell := range row {
				nr[j] = substituteVars(cell, vars)
			}
			tbl[i] = nr
		}
		st.table = tbl
	}
	return st
}

func loadAllFeatures(dir string) ([]gherkinScenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".feature") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no .feature files found in %s", dir)
	}
	var all []gherkinScenario
	for _, name := range names {
		scs, err := parseFeatureFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		all = append(all, scs...)
	}
	return all, nil
}

type stepBinding struct {
	re *regexp.Regexp
	fn func(t *testing.T, w *reviewWorld, st gherkinStep, m []string)
}

func runScenarioSteps(t *testing.T, sc gherkinScenario, w *reviewWorld, bindings []stepBinding, hit []atomic.Bool) {
	t.Helper()
	for _, st := range sc.steps {
		matched := false
		for i, b := range bindings {
			if m := b.re.FindStringSubmatch(st.text); m != nil {
				matched = true
				hit[i].Store(true)
				b.fn(t, w, st, m)
				break
			}
		}
		if !matched {
			t.Fatalf("%s:%d: unbound step: %s %s", sc.file, st.line, st.keyword, st.text)
		}
	}
}
