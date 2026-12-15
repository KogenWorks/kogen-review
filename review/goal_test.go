package review

import (
	"context"
	"errors"
	"testing"

	"github.com/KogenAI/kogen-loop/provider"
	"github.com/KogenAI/kogen-loop/sys"
)

func TestReviewGoalInterrupt(t *testing.T) {
	s := sys.New()
	err := new(run).reviewGoal(s.Context(), func(ctx context.Context) (*provider.Response, []any, error) {
		s.Interrupt("SIGINT")
		return nil, nil, ctx.Err()
	}, func(context.Context) ([]string, error) { return nil, nil })
	var in *sys.Interrupted
	if !errors.As(err, &in) || in.ExitCode() != 130 {
		t.Fatalf("got %v (%T), want SIGINT exit 130", err, err)
	}
}
