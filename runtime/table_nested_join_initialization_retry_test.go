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
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed NestedJoin = %d; want 0 after releasing temporary snapshots and index", got)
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
	if !ok {
		t.Fatal("matches value is not a table")
	}
	if nested.RowCount() != 1 {
		t.Fatalf("nested match rows = %d; want 1", nested.RowCount())
	}
	if keyCalls != 2 {
		t.Fatalf("lazy right key evaluations = %d; want 2", keyCalls)
	}
}


func TestNestedJoinReservesBaseIndexBeforeEvaluatingKeys(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	keyCalls := 0
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{lazyRecordValue([]LazyRecordField{
			{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				keyCalls++
				return NumberFromInt64(7), nil
			})},
		})},
	}

	// Measure the retained input snapshots independently of index creation.
	baseline := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := left.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := right.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	snapshotBytes := baseline.BytesConsumed()

	// The 64-byte fixed index reservation must fail before key evaluation.
	ctx := NewEvaluationContextWithLimits(nil, 100, snapshotBytes+63)
	if _, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("NestedJoin error = %v; want byte-budget error", err)
	}
	if keyCalls != 0 {
		t.Fatalf("right key evaluations = %d; want 0 before base index reservation", keyCalls)
	}
	if got := ctx.BytesConsumed(); got != snapshotBytes {
		t.Fatalf("bytes after rejected index reservation = %d; want snapshots only (%d)", got, snapshotBytes)
	}
}


func TestNestedJoinReleasesInvocationLocalIndexAfterSuccess(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	)

	context := NewEvaluationContextWithLimits(nil, 100, 4096)
	result, err := left.NestedJoin(context, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowCount() != 1 {
		t.Fatalf("NestedJoin rows = %d; want 1", result.RowCount())
	}

	// Rebuild the retained output shape in an independent context. Its exact
	// charge includes the nested table and outer result, but no hash index.
	expectedContext := NewEvaluationContextWithLimits(nil, 100, 4096)
	nestedValue, found := result.rows[0].Field("matches")
	if !found {
		t.Fatal("NestedJoin output missing matches")
	}
	nested, ok := nestedValue.Table()
	if !ok {
		t.Fatal("matches value is not a table")
	}
	expectedNested, err := newTableWithContext(nested.columns, nested.rows, expectedContext)
	if err != nil {
		t.Fatalf("rebuild expected nested output: %v", err)
	}
	fields, ok := result.rows[0].Fields()
	if !ok {
		t.Fatal("NestedJoin output row is not materialized")
	}
	for i := range fields {
		if fields[i].Name == "matches" {
			fields[i].Value = TableValue(expectedNested)
		}
	}
	expectedRow, err := RecordValue(fields...)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newTableWithContext(result.columns, []Value{expectedRow}, expectedContext); err != nil {
		t.Fatalf("rebuild expected outer output: %v", err)
	}

	want := expectedContext.BytesConsumed()
	if got := context.BytesConsumed(); got != want {
		t.Fatalf("NestedJoin retained bytes = %d; want %d (output only; input snapshots and invocation-local index must be released)", got, want)
	}
}


func TestNestedJoinReleasesInputSnapshotsWhenRightMaterializationFails(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	)

	context := NewEvaluationContextWithLimits(nil, 100, 4096)
	// Left snapshot admission consumes 64 schema bytes and 24 row-slot bytes.
	// A limit of 88 rejects the right snapshot's first reservation.
	context.byteLimit = 88
	if _, err := left.NestedJoin(context, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("NestedJoin error = %v; want ErrEvaluationByteLimit", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after right snapshot admission failure = %d; want 0", got)
	}
}
