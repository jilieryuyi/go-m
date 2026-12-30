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
				result, err := listSetFilterListsValue(test.inputs, NewEvaluationContext(), test.operation)
				if err != nil {
					t.Fatal(err)
				}
				iterator, err := NewListIterator(result, NewEvaluationContext())
				if err != nil {
					t.Fatal(err)
				}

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
				_ = iterator.Close()
			}
		})
	}
}

func TestListSetFilterDistinctIndexCancellationHasItemContext(t *testing.T) {
	newResult := func() *ListIterator {
		t.Helper()
		// Yield a lazy composite item: the initial seen lookup must use the
		// structural fallback, while snapshotting materializes the item so
		// distinct-index insertion exercises eager fingerprint checkpoints.
		lazyItem := &listGeneratorData{}
		lazyItem.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 {
				return NumberFromInt64(7), true, nil
			}
			return Value{}, false, nil
		}
		// Keep the outer input eager so the iterator yields the lazy composite
		// directly; snapshotting must turn that item into an eager composite.
		first := ListValue(Value{kind: KindList, listGenerator: lazyItem})
		result, err := listSetFilterValueWithMembership(
			first,
			nil,
			NewEvaluationContext(),
			"intersect",
		)
		if err != nil {
			t.Fatal(err)
		}
		iterator, err := NewListIterator(result, NewEvaluationContext())
		if err != nil {
			t.Fatal(err)
		}
		return iterator
	}

	// Measure the actual number of cancellation checkpoints on this path
	// instead of assuming a fixed upper bound. The sweep below then covers
	// every checkpoint, including those added by future iterator changes.
	baseline := newCancelAfterErrContext(int32(^uint32(0) >> 1))
	baselineIterator := newResult()
	_, baselineOK, baselineErr := baselineIterator.NextWithContext(NewEvaluationContextWithContext(baseline))
	baseline.cancel()
	_ = baselineIterator.Close()
	if baselineErr != nil || !baselineOK {
		t.Fatalf("uncancelled first read = ok:%t err:%v; want one result", baselineOK, baselineErr)
	}
	if baseline.checks == 0 {
		t.Fatal("first read did not exercise any cancellation checkpoints")
	}

	var cancellationErrors []string
	canceledChecks := 0
	for checkpoint := int32(1); checkpoint <= baseline.checks; checkpoint++ {
		iterator := newResult()
		host := newCancelAfterErrContext(checkpoint)
		_, _, nextErr := iterator.NextWithContext(NewEvaluationContextWithContext(host))
		host.cancel()
		_ = iterator.Close()
		if errors.Is(nextErr, context.Canceled) {
			canceledChecks++
			if strings.Contains(nextErr.Error(), "List.intersect first input item 0 distinct index") {
				return
			}
			if len(cancellationErrors) < 8 {
				cancellationErrors = append(cancellationErrors, fmt.Sprintf("checkpoint %d: %v", checkpoint, nextErr))
			}
		}
	}
	t.Fatalf("no cancellation checkpoint among %d checks exercised the distinct-index error path with item context; cancellation errors (%d): %v",
		baseline.checks, canceledChecks, cancellationErrors)
}
