package review

import "strings"

const (
	RequestModelLine = "Model: not applicable — the request is the whole contract"
	RequestSection   = "## Request"
)

func IsRequestIntent(text string) bool {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	head, _, found := strings.Cut(normalized, "\n## ")
	return found && strings.Contains(head+"\n", "\n"+RequestModelLine+"\n") && strings.Contains(normalized, "\n"+RequestSection+"\n")
}
