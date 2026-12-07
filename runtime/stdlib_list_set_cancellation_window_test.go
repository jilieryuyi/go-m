package runtime

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// cancelAfterErrContext deterministically cancels on a selected Err checkpoint.
// It lets tests exercise narrow cancellation windows without sleeps or races.
type cancelAfterErrContext struct {
	context.Context
	cancel context.CancelFunc
	limit int32
	calls atomic.Int32
}

func newCancelAfterErrContext(limit int32) *cancelAfterErrContext {
	base, cancel := context.WithCancel(context.Background())
	return &cancelAfterErrContext{Context: base, cancel: cancel, limit: limit}
}

func (ctx *cancelAfterErrContext) Err() error {
	if ctx.calls.Add(1) >= ctx.limit {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

func TestListSetOperationsPublishIndexedOutputAfterCancellation(t *testing.T) {
	cases := []struct {
		name string
		expression string
		source Value
	}{
		{name: "distinct", expression: "List.Distinct(source)", source: ListValue(NumberFromInt64(7))},
		{name: "union", expression: "List.Union(source)", source: ListValue(ListValue(NumberFromInt64(7)))},
		{name: "intersect", expression: "List.Intersect(source)", source: ListValue(ListValue(NumberFromInt64(7)), ListValue(NumberFromInt64(7)))},
		{name: "difference", expression: "List.Difference(source)", source: ListValue(ListValue(NumberFromInt64(7)), ListValue())},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			for checkpoint := int32(1); checkpoint <= 32; checkpoint++ {
				result := evaluateListExpressionWithSource(t, test.expression, test.source)
				cancelContext := newCancelAfterErrContext(checkpoint)
				value, ok, err := result.ListItem(NewEvaluationContextWithContext(cancelContext), 0)
				cancelContext.cancel()
				if err != nil && !errors.Is(err, context.Canceled) {
					t.Fatalf("checkpoint %d: first read error = %v; want cancellation or success", checkpoint, err)
				}
				if err == nil && (!ok || value.String() != "7") {
					t.Fatalf("checkpoint %d: first read = %v, ok:%t; want 7", checkpoint, value, ok)
				}
				if errors.Is(err, context.Canceled) {
					retried, retryOK, retryErr := result.ListItem(NewEvaluationContext(), 0)
					if retryErr != nil || !retryOK || retried.String() != "7" {
						t.Fatalf("checkpoint %d: retry = %v, ok:%t err:%v; want published 7", checkpoint, retried, retryOK, retryErr)
					}
				}
			}
		})
	}
}
