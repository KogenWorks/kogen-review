package review

import (
	"errors"
	"os"
	"path/filepath"
)

const reviewKnowledgePath = ".kogen/local/knowledge/review.md"
const reviewKnowledgeHeader = "Knowledge for the Review phase"

func reviewKnowledge(root string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(root, reviewKnowledgePath))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return []string{reviewKnowledgeHeader + "\n\n" + string(data)}, nil
}
