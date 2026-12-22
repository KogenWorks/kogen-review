package review

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/KogenAI/kogen-coordinator/git"
)

// A line diff repeats a changed line whole, so a hunk with a long line is shown by the pieces of
// Git's word diff instead: every removed and added piece, and long unchanged text shortened.

const (
	// longLineBytes is the most bytes a line, without sign and line end, has in a hunk that stays
	// a line diff.
	longLineBytes = 4096
	// keptBytes is the most bytes of unchanged text shown on each side of a change.
	keptBytes = 200
)

// shortenedNotice opens the diff block of a path with a shortened hunk.
const shortenedNotice = "Long unchanged text in this diff is shortened and the checkout holds the full text; in a shortened hunk every piece stands on its own line and a line with only ~ is a line end.\n"

// piecePattern splits a line at brackets, commas and semicolons; every byte belongs to a piece.
const piecePattern = `[][(){},;]|[^][(){},;]+`

// shownDiff is the diff of paths from a to b, taken literally, with renames detected when rename
// is true: line is Git's line diff and shown is what the review shows of it.
func shownDiff(repo *git.Repo, a, b string, rename bool, paths ...string) (line, shown string, err error) {
	if len(paths) == 0 {
		return "", "", nil
	}
	detect := "--no-renames"
	if rename {
		detect = "-M"
	}
	diff := func(extra ...string) (string, error) {
		args := append([]string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", detect}, extra...)
		args = append(args, a, b, "--")
		for _, p := range paths {
			args = append(args, ":(literal)"+p)
		}
		return repo.OK(args...)
	}
	if line, err = diff(); err != nil {
		return "", "", err
	}
	shown = line
	hunks := splitHunks(line)
	for _, h := range hunks {
		if !hasLongLine(h.body) {
			continue
		}
		words, err := diff("--word-diff=porcelain", "--word-diff-regex="+piecePattern)
		if err != nil {
			return "", "", err
		}
		shown = shortenHunks(hunks, splitHunks(words))
		break
	}
	return strings.ToValidUTF8(line, "�"), strings.ToValidUTF8(shown, "�"), nil
}

// diffHunk is one hunk of a diff: lead is the text before its body, from the end of the previous
// body through its @@ line. A lead that starts a path's block starts with its "diff --git" line;
// a block without a hunk is a lead without a body.
type diffHunk struct{ lead, body string }

// splitHunks cuts a diff into its hunks; joined, the leads and bodies are the diff again.
func splitHunks(diff string) []diffHunk {
	var out []diffHunk
	var lead, body strings.Builder
	open := false
	flush := func() {
		out = append(out, diffHunk{lead.String(), body.String()})
		lead.Reset()
		body.Reset()
		open = false
	}
	for _, l := range strings.SplitAfter(diff, "\n") {
		header := strings.HasPrefix(l, "@@ ")
		// A block without a hunk (a binary file, a mode change) ends at the next block.
		if open && header || lead.Len() > 0 && strings.HasPrefix(l, "diff --git ") {
			flush()
		}
		if open {
			body.WriteString(l)
			continue
		}
		lead.WriteString(l)
		open = header
	}
	flush()
	return out
}

// hasLongLine reports whether a line diff's hunk body has a line over longLineBytes.
func hasLongLine(body string) bool {
	for _, l := range strings.Split(body, "\n") {
		if l != "" && l[0] != '\\' && len(strings.TrimSuffix(l[1:], "\r")) > longLineBytes {
			return true
		}
	}
	return false
}

// shortenHunks is the line diff of hunks with each hunk that has a long line shown by its pieces
// (words are the hunks of the word diff), when they lose nothing and are smaller. The notice opens
// each path's block that has such a hunk.
func shortenHunks(hunks, words []diffHunk) string {
	var out, block strings.Builder
	shortened := false
	end := func() {
		if shortened {
			out.WriteString(shortenedNotice)
		}
		out.WriteString(block.String())
		block.Reset()
		shortened = false
	}
	for i, h := range hunks {
		if strings.HasPrefix(h.lead, "diff --git ") {
			end()
		}
		body := h.body
		if i < len(words) && hasLongLine(body) {
			if s, ok := pieceHunk(body, words[i].body); ok && len(s) < len(body) {
				body, shortened = s, true
			}
		}
		block.WriteString(h.lead)
		block.WriteString(body)
	}
	end()
	return out.String()
}

// diffPiece is one piece of a word diff: sign is ' ' (unchanged), '-' or '+'.
type diffPiece struct {
	sign byte
	text string
}

// pieceHunk is the body of a hunk shown by the pieces of its word diff (words), or false when
// the old or the new text of the line diff (lines) cannot be rebuilt from them. A line end belongs
// to one side only when its line holds only removed or only added pieces.
func pieceHunk(lines, words string) (string, bool) {
	var before, after, noNewline strings.Builder
	var last byte
	for _, l := range strings.SplitAfter(lines, "\n") {
		if l == "" {
			continue
		}
		switch l[0] {
		case '\\':
			side := ""
			switch last {
			case '-':
				side = " (removed side)"
			case '+':
				side = " (added side)"
			}
			noNewline.WriteString("\\ No newline at end of file" + side + "\n")
		case '-':
			before.WriteString(l[1:])
		case '+':
			after.WriteString(l[1:])
		default:
			// A blank context line has no space under diff.suppressBlankEmpty.
			text := strings.TrimPrefix(l, " ")
			before.WriteString(text)
			after.WriteString(text)
		}
		last = l[0]
	}

	var oldText, newText, shown strings.Builder
	var line []diffPiece
	for _, l := range strings.Split(words, "\n") {
		if l == "" {
			continue
		}
		if l != "~" {
			if n := len(line); n > 0 && l[0] == ' ' && line[n-1].sign == ' ' {
				line[n-1].text += l[1:]
			} else {
				line = append(line, diffPiece{l[0], l[1:]})
			}
			continue
		}
		var kept, removed, added bool
		for i, p := range line {
			switch p.sign {
			case '-':
				removed = true
				oldText.WriteString(p.text)
			case '+':
				added = true
				newText.WriteString(p.text)
			default:
				kept = true
				oldText.WriteString(p.text)
				newText.WriteString(p.text)
				p.text = shortenUnchanged(p.text, i > 0, i < len(line)-1)
			}
			shown.WriteByte(p.sign)
			shown.WriteString(p.text + "\n")
		}
		if kept || removed || !added {
			oldText.WriteString("\n")
		}
		if kept || added || !removed {
			newText.WriteString("\n")
		}
		shown.WriteString("~\n")
		line = line[:0]
	}
	if len(line) > 0 || oldText.String() != before.String() || newText.String() != after.String() {
		return "", false
	}
	return shown.String() + noNewline.String(), true
}

// shortenUnchanged keeps at most keptBytes of unchanged text on each side that touches a change,
// cut between characters, and names the bytes left out. Text of a line without a change keeps
// both its ends.
func shortenUnchanged(text string, changeBefore, changeAfter bool) string {
	head, tail := 0, 0
	if changeBefore || !changeAfter {
		head = keptBytes
	}
	if changeAfter || !changeBefore {
		tail = keptBytes
	}
	if len(text) <= head+tail {
		return text
	}
	for head > 0 && !utf8.RuneStart(text[head]) {
		head--
	}
	end := len(text) - tail
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	return fmt.Sprintf("%s...[%d bytes left out]...%s", text[:head], end-head, text[end:])
}
