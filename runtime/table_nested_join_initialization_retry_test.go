package runtime

import (
	"errors"
	"testing"
)

func TestNestedJoinRollsBackIndexBudgetAfterTransientBuildKeyFailure(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	keyCalls := 0
	lazyRight := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return NumberFromInt64(7), nil
		})},
	})
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{
			joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(99)}),
			lazyRight,
		},
	}

	// Establish the exact retained-snapshot cost without forcing the lazy key.
	baseline := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := left.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := right.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	snapshotBytes := baseline.BytesConsumed()

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first NestedJoin error = %v; want transient byte-budget error", err)
	}
	if got := ctx.BytesConsumed(); got != snapshotBytes {
		t.Fatalf("bytes after failed NestedJoin = %d; want retained snapshots only (%d)", got, snapshotBytes)
	}

	result, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatalf("same-context NestedJoin retry: %v", err)
	}
	if result.RowCount() != 1 {
		t.Fatalf("NestedJoin rows = %d; want 1", result.RowCount())
	}
	nestedValue, found := result.rows[0].Field("matches")
	if !found {
		t.Fatal("NestedJoin output missing matches column")
	}
	nested, ok := nestedValue.Table()
	if !ok || nested.RowCount() != 1 {
		t.Fatalf("matches value table=%t rows=%d; want one nested match", ok, func() int { if ok { return nested.RowCount() }; return -1 }())
	}
	if keyCalls != 2 {
		t.Fatalf("lazy right key evaluations = %d; want 2", keyCalls)
	}
}
