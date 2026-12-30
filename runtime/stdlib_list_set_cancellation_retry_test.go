package runtime

import (
	"context"
	"errors"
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
	for checkpoint := int32(1); checkpoint <= 64; checkpoint++ {
		// Keep the first-input item lazy during the initial seen-set lookup.
		// That lookup must not eagerly fingerprint it; snapshotting then
		// materializes the item, so cancellation can be targeted specifically
		// inside the subsequent distinct-index fingerprint/insertion path.
		firstItem := &listGeneratorData{}
		firstItem.next = func(_ *EvaluationContext, index int64) (Value, bool, error) {
			if index == 0 {
				return NumberFromInt64(7), true, nil
			}
			return Value{}, false, nil
		}
		result, err := listSetFilterValueWithMembership(
			ListValue(Value{kind: KindList, listGenerator: firstItem}),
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
		host := newCancelAfterErrContext(checkpoint)
		_, _, nextErr := iterator.NextWithContext(NewEvaluationContextWithContext(host))
		host.cancel()
		_ = iterator.Close()
		if errors.Is(nextErr, context.Canceled) &&
			strings.Contains(nextErr.Error(), "List.intersect first input item 0 distinct index") {
			return
		}
	}
	t.Fatal("no cancellation checkpoint exercised the distinct-index error path with item context")
}
