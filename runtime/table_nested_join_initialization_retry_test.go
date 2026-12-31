package runtime

import (
	"context"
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

	// Measure the retained input snapshots independently of index creation.
	// Use an eager right row here: materializing the baseline must not execute
	// the lazy key callback whose ordering this test is intended to verify.
	baselineRight := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	)
	baseline := NewEvaluationContextWithLimits(nil, 100, 4096)
	if _, err := left.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := baselineRight.Materialize(baseline, 0); err != nil {
		t.Fatal(err)
	}
	snapshotBytes := baseline.BytesConsumed()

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

	// The 64-byte fixed index reservation must fail before key evaluation.
	ctx := NewEvaluationContextWithLimits(nil, 100, snapshotBytes+63)
	if _, err := left.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("NestedJoin error = %v; want byte-budget error", err)
	}
	if keyCalls != 0 {
		t.Fatalf("right key evaluations = %d; want 0 before base index reservation", keyCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after rejected index reservation = %d; want 0 after releasing temporary snapshots", got)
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
	expectedNested, err := newTableAdoptingRowsWithContextAndPayload(nested.columns, nested.rows, expectedContext)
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
	// NestedJoin deliberately defers validation of the nested table-valued
	// column: the right-side table was already validated at its own boundary.
	// Mirror that boundary here so the expected budget does not recursively
	// materialize and charge a second copy of the nested payload.
	if _, err := newTableWithContext(result.columns, []Value{expectedRow}, expectedContext, "matches"); err != nil {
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

	context := NewEvaluationContextWithLimits(nil, 100, 88)
	// Left snapshot admission consumes 64 schema bytes and 24 row-slot bytes.
	// An 88-byte limit rejects the right snapshot's first reservation.
	if _, err := left.NestedJoin(context, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("NestedJoin error = %v; want ErrEvaluationByteLimit", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after right snapshot admission failure = %d; want 0", got)
	}
}


func TestNestedJoinCancellationReleasesSnapshotsAndIndexBeforeRetry(t *testing.T) {
	left := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	rightKeyCalls := 0
	right := &Table{
		columns: []TableColumn{{Name: "key"}},
		rows: []Value{lazyRecordValue([]LazyRecordField{
			{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
				rightKeyCalls++
				return NumberFromInt64(7), nil
			})},
		})},
	}

	host, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := NewEvaluationContextWithContext(host)
	if _, err := left.NestedJoin(cancelled, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled NestedJoin error = %v; want context.Canceled", err)
	}
	if got := cancelled.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cancelled NestedJoin = %d; want 0", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 100, 4096)
	result, err := left.NestedJoin(retry, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftOuter)
	if err != nil {
		t.Fatalf("fresh-context retry after cancellation: %v", err)
	}
	if result.RowCount() != 1 {
		t.Fatalf("retry result rows = %d; want 1", result.RowCount())
	}
	if rightKeyCalls != 1 {
		t.Fatalf("right key evaluations = %d; want cached single successful evaluation", rightKeyCalls)
	}
}


// RightAnti discards every matched left row. Its temporary match slice must
// be refunded per row rather than accumulating until the whole join returns.
func TestNestedJoinRightAntiRefundsDiscardedMatchStagingPerLeftRow(t *testing.T) {
	leftOne := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	leftMany := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	)

	// Find the smallest budget that admits one left-row match. The same
	// operation with four left rows needs only the additional retained input
	// snapshot bytes; the one-row temporary match staging is reused per row.
	var oneRowMinimum int64 = -1
	for limit := int64(0); limit <= 8192; limit++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, limit)
		_, err := leftOne.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindRightAnti)
		if err == nil {
			oneRowMinimum = limit
			break
		}
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("one-row budget probe at %d bytes: %v", limit, err)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("one-row failed probe retained %d bytes at limit %d", got, limit)
		}
	}
	if oneRowMinimum < 0 {
		t.Fatal("could not find a successful one-row budget")
	}

	oneSnapshotContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := leftOne.Materialize(oneSnapshotContext, 0); err != nil {
		t.Fatal(err)
	}
	manySnapshotContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := leftMany.Materialize(manySnapshotContext, 0); err != nil {
		t.Fatal(err)
	}
	snapshotDelta := manySnapshotContext.BytesConsumed() - oneSnapshotContext.BytesConsumed()
	if snapshotDelta < 0 {
		t.Fatalf("many-row snapshot delta=%d, want non-negative", snapshotDelta)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, oneRowMinimum+snapshotDelta)
	result, err := leftMany.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindRightAnti)
	if err != nil {
		t.Fatalf("four-row RightAnti with reusable staging budget: %v", err)
	}
	if result.RowCount() != 0 {
		t.Fatalf("RightAnti rows=%d, want 0 because every right row matched", result.RowCount())
	}
}


// LeftAnti also discards each matched left row. Its temporary match staging
// must be refunded before the next left row is processed.
func TestNestedJoinLeftAntiRefundsDiscardedMatchStagingPerLeftRow(t *testing.T) {
	leftOne := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	leftMany := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(7)}),
	)
	right := joinTestTable(t, []TableColumn{{Name: "key"}},
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
		joinTestNumberRow(t, RecordField{Name: "key", Value: NumberFromInt64(7)}),
	)

	var oneRowMinimum int64 = -1
	for limit := int64(0); limit <= 8192; limit++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, limit)
		_, err := leftOne.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftAnti)
		if err == nil {
			oneRowMinimum = limit
			break
		}
		if !errors.Is(err, ErrEvaluationByteLimit) {
			t.Fatalf("one-row LeftAnti budget probe at %d bytes: %v", limit, err)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("one-row LeftAnti failed probe retained %d bytes at limit %d", got, limit)
		}
	}
	if oneRowMinimum < 0 {
		t.Fatal("could not find a successful one-row LeftAnti budget")
	}

	oneSnapshotContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := leftOne.Materialize(oneSnapshotContext, 0); err != nil {
		t.Fatal(err)
	}
	manySnapshotContext := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	if _, err := leftMany.Materialize(manySnapshotContext, 0); err != nil {
		t.Fatal(err)
	}
	snapshotDelta := manySnapshotContext.BytesConsumed() - oneSnapshotContext.BytesConsumed()
	if snapshotDelta < 0 {
		t.Fatalf("many-row LeftAnti snapshot delta=%d, want non-negative", snapshotDelta)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, oneRowMinimum+snapshotDelta)
	result, err := leftMany.NestedJoin(ctx, right, []string{"id"}, []string{"key"}, "matches", JoinKindLeftAnti)
	if err != nil {
		t.Fatalf("four-row LeftAnti with reusable staging budget: %v", err)
	}
	if result.RowCount() != 0 {
		t.Fatalf("LeftAnti rows=%d, want 0 because every left row matched", result.RowCount())
	}
}
