package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestListSetFilterCancellationWindowsResumeWithoutLosingOutput(t *testing.T) {
	tests := []struct {
		name      string
		operation string
		inputs    Value
		want      []string
	}{
		{
			name:      "intersect",
			operation: "intersect",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2), NumberFromInt64(3)),
			),
			want: []string{"2", "3"},
		},
		{
			name:      "difference",
			operation: "difference",
			inputs: ListValue(
				ListValue(NumberFromInt64(1), NumberFromInt64(2), NumberFromInt64(3)),
				ListValue(NumberFromInt64(2)),
			),
			want: []string{"1", "3"},
		},
	}

	for _, test := range tests {
		test := test
		t.Run(test.name, func(t *testing.T) {
			for checkpoint := int32(1); checkpoint <= 64; checkpoint++ {
				func() {
					result, err := listSetFilterListsValue(test.inputs, NewEvaluationContext(), test.operation)
					if err != nil {
						t.Fatal(err)
					}
					iterator, err := NewListIterator(result, NewEvaluationContext())
					if err != nil {
						t.Fatal(err)
					}
					defer func() {
						if closeErr := iterator.Close(); closeErr != nil {
							t.Errorf("close List-set cancellation iterator: %v", closeErr)
						}
					}()

					host := newCancelAfterErrContext(checkpoint)
					value, ok, firstErr := iterator.NextWithContext(NewEvaluationContextWithContext(host))
					host.cancel()
					if errors.Is(firstErr, context.Canceled) {
						value, ok, firstErr = iterator.NextWithContext(NewEvaluationContext())
					}
					if firstErr != nil || !ok || value.String() != test.want[0] {
						t.Fatalf("checkpoint %d first result = %v, ok:%t err:%v; want %s",
							checkpoint, value, ok, firstErr, test.want[0])
					}

					got := []string{value.String()}
					for {
						next, nextOK, nextErr := iterator.NextWithContext(NewEvaluationContext())
						if nextErr != nil {
							t.Fatalf("checkpoint %d next result: %v", checkpoint, nextErr)
						}
						if !nextOK {
							break
						}
						got = append(got, next.String())
					}
					if len(got) != len(test.want) {
						t.Fatalf("checkpoint %d results = %v; want %v", checkpoint, got, test.want)
					}
					for index := range got {
						if got[index] != test.want[index] {
							t.Fatalf("checkpoint %d results = %v; want %v", checkpoint, got, test.want)
						}
					}
				}()
			}
		})
	}
}

func TestListSetFilterDistinctIndexCancellationHasItemContext(t *testing.T) {
	value := ListValue(NumberFromInt64(7))
	newAttempt := func(host *cancelAfterErrContext) error {
		set := &listValueSet{}
		cursor := 0
		return addListSetDistinctIndex(
			set,
			value,
			NewEvaluationContextWithContext(host),
			"intersect",
			0,
			&cursor,
		)
	}

	// Measure checkpoints in the distinct-index operation itself. Upstream
	// iterator and snapshot cancellation windows are deliberately excluded so
	// this test proves the item-context wrapper around index insertion.
	baseline := newCancelAfterErrContext(int32(^uint32(0) >> 1))
	if err := newAttempt(baseline); err != nil {
		baseline.cancel()
		t.Fatalf("uncancelled distinct-index insertion: %v", err)
	}
	baseline.cancel()
	if baseline.checks == 0 {
		t.Fatal("distinct-index insertion did not exercise any cancellation checkpoints")
	}

	var cancellationErrors []string
	for checkpoint := int32(1); checkpoint <= baseline.checks; checkpoint++ {
		host := newCancelAfterErrContext(checkpoint)
		err := newAttempt(host)
		host.cancel()
		if errors.Is(err, context.Canceled) &&
			strings.Contains(err.Error(), "List.intersect first input item 0 distinct index") {
			return
		}
		if errors.Is(err, context.Canceled) {
			cancellationErrors = append(cancellationErrors, fmt.Sprintf("checkpoint %d: %v", checkpoint, err))
		}
	}
	t.Fatalf("no cancellation checkpoint among %d distinct-index checks preserved item context; cancellation errors: %v",
		baseline.checks, cancellationErrors)
}
