package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestNestedJoinSingleComparerCancellationDoesNotPublishMatch(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	)

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "CancelAfterMatch",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			cancel()
			return NumberFromInt64(0), nil
		},
	})

	ctx := NewEvaluationContextWithContext(host)
	result, err := left.NestedJoin(ctx, right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("NestedJoin with single-candidate comparer cancellation error = %v; want context.Canceled (result=%v)", err, result)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls = %d; want 1", comparerCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after comparer cancellation = %d; want 0", got)
	}
}

func TestNestedJoinComparerCancellationReleasesResourcesAndRetries(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	)

	host, cancel := context.WithCancel(context.Background())
	comparerCalls := 0
	comparer := FunctionValue(&NativeFunction{
		Name: "EqualKey",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			comparerCalls++
			if comparerCalls == 1 {
				cancel()
			}
			return NumberFromInt64(0), nil
		},
	})

	cancelled := NewEvaluationContextWithContext(host)
	if _, err := left.NestedJoin(cancelled, right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter, []Value{comparer}); !errors.Is(err, context.Canceled) {
		t.Fatalf("NestedJoin with comparer cancellation error = %v; want context.Canceled", err)
	}
	if got := cancelled.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after comparer cancellation = %d; want 0", got)
	}
	if comparerCalls != 1 {
		t.Fatalf("comparer calls before cancellation exit = %d; want 1", comparerCalls)
	}

	retry := NewEvaluationContextWithLimits(nil, 100, 4096)
	result, err := left.NestedJoin(retry, right,
		[]string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter, []Value{comparer})
	if err != nil {
		t.Fatalf("NestedJoin retry with fresh context: %v", err)
	}
	if result.RowCount() != 1 {
		t.Fatalf("NestedJoin retry outer rows = %d; want 1", result.RowCount())
	}
	nestedValue, found := result.rows[0].Field("matches")
	if !found {
		t.Fatal("NestedJoin retry result is missing matches column")
	}
	nested, ok := nestedValue.Table()
	if !ok {
		t.Fatal("NestedJoin retry matches value is not a table")
	}
	if nested.RowCount() != 2 {
		t.Fatalf("NestedJoin retry nested rows = %d; want 2", nested.RowCount())
	}
	if comparerCalls != 3 {
		t.Fatalf("total comparer calls = %d; want 3 (one before cancellation, two on retry)", comparerCalls)
	}
}
