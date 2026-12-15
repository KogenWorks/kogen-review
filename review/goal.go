package review

import (
	"context"

	"github.com/KogenAI/kogen-loop/loop"
	"github.com/KogenAI/kogen-loop/provider"
)

type reviewRequest func(context.Context) (*provider.Response, []any, error)

func (send reviewRequest) Request(ctx context.Context, _ loop.Request) (*provider.Response, []any, error) {
	return send(ctx)
}

func (r *run) reviewGoal(ctx context.Context, send reviewRequest, check loop.Goal) error {
	g := loop.GoalLoop{
		Round:     loop.Round{Terminal: append(ToolNames, SubmitReviewTool)},
		Requester: send,
		Goal:      check,
		Tree:      func(context.Context) (string, error) { return r.seenTree(), nil },
	}
	result, err := g.Run(ctx, r.sess.Input)
	if err != nil {
		return err
	}
	if result.Outcome != loop.GoalReached {
		return r.invalidStop(result.Unmet, "review_unchanged", false)
	}
	return nil
}
