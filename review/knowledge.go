package review

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/KogenAI/kogen-coordinator/rules"
)

const reviewKnowledgePath = ".kogen/local/knowledge/review.md"
const reviewKnowledgeHeader = "Knowledge for the Review phase"

func reviewKnowledge(ctx context.Context, root string) (*rules.Snapshot, []string, error) {
	snap, err := rules.Load(ctx, root, rules.Options{})
	if errors.Is(err, rules.ErrNotConfigured) {
		snap = nil
	} else if err != nil {
		return nil, nil, err
	}
	var messages []string
	if snap != nil {
		messages = append(messages, rulesText(snap))
	}
	data, err := os.ReadFile(filepath.Join(root, reviewKnowledgePath))
	if err == nil {
		messages = append(messages, reviewKnowledgeHeader+"\n\n"+string(data))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	return snap, messages, nil
}
