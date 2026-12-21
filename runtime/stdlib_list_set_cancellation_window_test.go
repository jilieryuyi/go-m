package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
)

// cancelAfterErrContext deterministically cancels on a selected Err checkpoint.
// It lets tests exercise narrow cancellation windows without sleeps or races.
type cancelAfterErrContext struct {
	context.Context
	cancel   context.CancelFunc
	cancelAt int32
	checks   int32
}

func newCancelAfterErrContext(limit int32) *cancelAfterErrContext {
	base, cancel := context.WithCancel(context.Background())
	return &cancelAfterErrContext{Context: base, cancel: cancel, cancelAt: limit}
}

func (c *cancelAfterErrContext) Err() error {
	if atomic.AddInt32(&c.checks, 1) >= c.cancelAt {
		c.cancel()
	}
	return c.Context.Err()
}

func TestListSetOperationsPublishIndexedOutputAfterCancellation(t *testing.T) {
	cases := []struct {
		name       string
		expression string
		source     Value
	}{
		{name: "distinct", expression: "List.Distinct(source)", source: ListValue(NumberFromInt64(7))},
		{name: "union", expression: "List.Union(source)", source: ListValue(ListValue(NumberFromInt64(7)))},
		{name: "intersect", expression: "List.Intersect(source)", source: ListValue(ListValue(NumberFromInt64(7)), ListValue(NumberFromInt64(7)))},
		{name: "difference", expression: "List.Difference(source)", source: ListValue(ListValue(NumberFromInt64(7)), ListValue())},
	}

	for _, test := range cases {
		test := test
		t.Run(test.name, func(t *testing.T) {
			for checkpoint := int32(1); checkpoint <= 32; checkpoint++ {
				result := evaluateListExpressionWithSource(t, test.expression, test.source)
				cancelContext := newCancelAfterErrContext(checkpoint)
				value, err := result.ListItem(NewEvaluationContextWithContext(cancelContext), 0)
				cancelContext.cancel()
				if err != nil && !errors.Is(err, context.Canceled) {
					t.Fatalf("checkpoint %d: first read error = %v; want cancellation or success", checkpoint, err)
				}
				if err == nil && value.String() != "7" {
					t.Fatalf("checkpoint %d: first read = %v; want 7", checkpoint, value)
				}
				if errors.Is(err, context.Canceled) {
					retried, retryErr := result.ListItem(NewEvaluationContext(), 0)
					if retryErr != nil || retried.String() != "7" {
						t.Fatalf("checkpoint %d: retry = %v err:%v; want published 7", checkpoint, retried, retryErr)
					}
				}
			}
		})
	}
}

func TestListSetOperationSupportsConcurrentIndependentIterators(t *testing.T) {
	cases := []struct {
		name       string
		expression string
		source     Value
		want       []string
	}{
		{name: "distinct", expression: "List.Distinct(source)", source: ListValue(NumberFromInt64(1), NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), want: []string{"1", "2", "3"}},
		{name: "union", expression: "List.Union(source)", source: ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2)), ListValue(NumberFromInt64(2), NumberFromInt64(3))), want: []string{"1", "2", "3"}},
		{name: "intersect", expression: "List.Intersect(source)", source: ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), ListValue(NumberFromInt64(2), NumberFromInt64(3))), want: []string{"2", "3"}},
		{name: "difference", expression: "List.Difference(source)", source: ListValue(ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)), ListValue(NumberFromInt64(2))), want: []string{"1", "3"}},
	}

	for _, test := range cases {
		test := test
		t.Run(test.name, func(t *testing.T) {
			result := evaluateListExpressionWithSource(t, test.expression, test.source)
			const consumers = 2
			errs := make(chan error, consumers)
			for consumer := 0; consumer < consumers; consumer++ {
				go func() {
					iterator, err := NewListIterator(result, NewEvaluationContext())
					if err != nil {
						errs <- err
						return
					}
					defer iterator.Close()
					for index, want := range test.want {
						value, ok, nextErr := iterator.Next()
						if nextErr != nil {
							errs <- nextErr
							return
						}
						if !ok || value.String() != want {
							errs <- fmt.Errorf("item %d = %v, ok:%t; want %s", index, value, ok, want)
							return
						}
					}
					if _, ok, nextErr := iterator.Next(); nextErr != nil || ok {
						errs <- fmt.Errorf("EOF read = ok:%t err:%v; want EOF", ok, nextErr)
						return
					}
					errs <- nil
				}()
			}
			for consumer := 0; consumer < consumers; consumer++ {
				if err := <-errs; err != nil {
					t.Fatalf("consumer %d: %v", consumer, err)
				}
			}
		})
	}
}
