package contract

import (
	"context"
	"testing"

	"github.com/KogenAI/kogen-executor/executor"
	"github.com/KogenAI/kogen-review/review"
)

// Only a refused, identical verdict correction should reach Build's invalid-review recovery.
func TestExternalRepeatedVerdictCorrection(t *testing.T) {
	const bad = `{"verdict":"maybe","findings":[]}`
	for _, tc := range []struct {
		name, second, reason string
		recover, measured    bool
	}{
		{"same", bad, executor.ReasonRepeatedFailure, true, false},
		{"different", `{"verdict":"changes","findings":[]}`, executor.ReasonRepeatedFailure, false, false},
		{"protocol", bad, executor.ReasonProtocol, false, false},
		{"measured", bad, executor.ReasonRepeatedFailure, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, h := newReview(t)
			x := &fakeExecutor{t: t, results: []executor.RoundResult{structured(bad), structured(tc.second)}}
			round := in.Tools.Round
			in.Tools.Round = func(ctx context.Context, sess executor.Session, input executor.Input) (executor.RoundResult, error) {
				if len(x.inputs) < 2 {
					return round(ctx, sess, input)
				}
				eq(t, "same feedback", input.Feedback == x.inputs[1].Feedback, tc.second == bad)
				var result executor.RoundResult
				if tc.measured {
					result.Usage = executor.Usage{Output: new(17), Source: "harness"}
				}
				return result, executor.Fail(tc.reason, "refused round")
			}
			res, err := review.NewExternal(x, externalDescriptor(), 8).Review(t.Context(), in, h)
			eq(t, "delivered rounds", len(eventsNamed(t, h, "executor_round")), 2)
			if !tc.recover {
				wantError(t, "unchanged executor stop", err, "executor", tc.reason)
				if res.Invalid != nil {
					t.Fatal("unexpected recovery")
				}
				return
			}
			wantError(t, "repeated correction", err, "candidate", "review_invalid")
			if res.Invalid == nil || res.Invalid.Reason != executor.ReasonRepeatedFailure || res.Invalid.RejectedVerdict != 2 ||
				len(res.Invalid.Problems) == 0 || res.Invalid.Base == nil {
				t.Fatalf("invalid review evidence: %+v", res.Invalid)
			}
		})
	}
}
