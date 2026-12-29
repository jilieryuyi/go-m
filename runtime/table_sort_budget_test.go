package runtime

import (
	"errors"
	"testing"
)

func newSortTestTable(t *testing.T) *Table {
	t.Helper()
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	return table
}

func TestTableSortChargesCallerByteBudget(t *testing.T) {
	table := newSortTestTable(t)

	ctx := NewEvaluationContextWithLimits(nil, 100, 1)
	_, err := table.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("SortBy error = %v, want byte budget limit", err)
	}
	// Failed reservations are atomic and the deferred working-set cleanup
	// must refund any earlier temporary charges before SortBy returns.
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes retained after failed SortBy = %d, want 0 after rollback", got)
	}
}

func TestTableSortUsesCallerRowBudgetForOutput(t *testing.T) {
	table := newSortTestTable(t)

	ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	_, err := table.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("SortBy error = %v, want row budget limit", err)
	}
}


func TestTableSortLazySourceDoesNotDoubleChargeMaterializedRows(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	rowCount, err := source.CountRows(NewEvaluationContext())
	if err != nil {
		t.Fatalf("count lazy source rows: %v", err)
	}
	ctx := NewEvaluationContextWithLimits(nil, rowCount, 1<<20)
	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil {
		t.Fatalf("SortBy at exact lazy-source row budget %d: %v", rowCount, err)
	}
	if result.RowCount() != int(rowCount) {
		t.Fatalf("sorted rows = %d, want %d", result.RowCount(), rowCount)
	}
}

func TestTableSortRollsBackTemporaryWorkingSetAndCanRetry(t *testing.T) {
	keyCalls := 0
	lazyRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 { return Value{}, ErrEvaluationByteLimit }
			return NumberFromInt64(1), nil
		})},
	})
	source := &Table{columns: []TableColumn{{Name: "key"}}, rows: []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		lazyRow,
	}}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{}); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first SortBy error = %v; want transient key error", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed SortBy = %d; want 0 temporary bytes", got)
	}

	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil { t.Fatalf("same-context SortBy retry: %v", err) }
	if result.RowCount() != 2 { t.Fatalf("sorted rows = %d; want 2", result.RowCount()) }
	if keyCalls != 2 { t.Fatalf("lazy key evaluations = %d; want 2", keyCalls) }
}

func TestTableSortReleasesTemporaryInputSnapshotAfterSuccess(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil { t.Fatal(err) }
	expected := NewEvaluationContext()
	if _, err := newTableWithContext(result.columns, result.rows, expected); err != nil {
		t.Fatalf("rebuild SortBy output budget: %v", err)
	}
	// The output slice passed to newTableWithContext is copied by the
	// constructor, so it is temporary and must be refunded with the working
	// set. Only the resulting table and detached source snapshot remain charged.
	want := expected.BytesConsumed() + blockingOperatorValidationBytes(t, source)
	if got := ctx.BytesConsumed(); got != want {
		t.Fatalf("SortBy retained bytes = %d; want output-only budget %d", got, want)
	}
}

func TestTableSortRollsBackWorkingSetWhenUnselectedLazyFieldFailsAndCanRetry(t *testing.T) {
	keyCalls := 0
	payloadCalls := 0
	lazyRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			return NumberFromInt64(1), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			if payloadCalls == 1 {
				return Value{}, ErrEvaluationByteLimit
			}
			return TextValue("recovered"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{
			lazyRow,
			mustRecord(t,
				RecordField{Name: "key", Value: NumberFromInt64(2)},
				RecordField{Name: "payload", Value: TextValue("other")},
			),
		},
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)

	if _, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{}); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first SortBy error = %v, want transient byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after failed output materialization = %d, want 0", got)
	}

	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil {
		t.Fatalf("same-context SortBy retry = %v", err)
	}
	payload, found := result.rows[0].Field("payload")
	if !found || payload.String() != "\"recovered\"" {
		t.Fatalf("retried payload = %v, found=%t; want recovered", payload, found)
	}
	if keyCalls != 1 || payloadCalls != 2 {
		t.Fatalf("lazy calls after retry: key=%d payload=%d; want 1 and 2", keyCalls, payloadCalls)
	}
}

func TestTableSortTransfersDetachedLazyFieldsIntoOutputRecord(t *testing.T) {
	payloadCalls := 0
	sourceRow := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(2), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("detached"), nil
		})},
	})
	source := &Table{
		columns: []TableColumn{{Name: "key"}, {Name: "payload"}},
		rows: []Value{sourceRow},
	}
	result, err := source.SortBy(NewEvaluationContext(), []SortCriterion{{Column: "key"}}, Value{})
	if err != nil {
		t.Fatalf("SortBy: %v", err)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload thunk calls = %d, want 1", payloadCalls)
	}
	row := result.rows[0]
	if row.kind != KindRecord || row.lazyFields != nil {
		t.Fatalf("sorted output row is not materialized: kind=%v lazy=%t", row.kind, row.lazyFields != nil)
	}
	if len(row.record) != 2 || cap(row.record) != 2 {
		t.Fatalf("output record field storage len/cap=%d/%d, want 2/2", len(row.record), cap(row.record))
	}
	if got, ok := row.Field("payload"); !ok || got.String() != "\"detached\"" {
		t.Fatalf("output payload=%v found=%t, want detached", got, ok)
	}
	if payloadCalls != 1 {
		t.Fatalf("payload thunk calls after read = %d, want still 1", payloadCalls)
	}
}

func TestTableSortAvoidsDetachedInputRowSnapshotBudget(t *testing.T) {
	source := newSortTestTable(t)
	outputBudget := NewEvaluationContext()
	if _, err := newTableWithContext(source.columns, source.rows, outputBudget); err != nil {
		t.Fatalf("measure normalized output budget: %v", err)
	}
	// Sort retains one ranked row (48 bytes), one key Value (24 bytes),
	// and one output row slot (24 bytes). The copying table constructor also
	// stages each normalized output row (24 bytes); neither allocation is an
	// additional detached snapshot of the immutable input row slice.
	workingBytes := int64(source.RowCount()) * 120
	limit := outputBudget.BytesConsumed() + workingBytes
	ctx := NewEvaluationContextWithLimits(nil, 100, limit)
	result, err := source.SortBy(ctx, []SortCriterion{{Column: "key"}}, Value{})
	if err != nil {
		t.Fatalf("SortBy at exact no-snapshot budget %d: %v", limit, err)
	}
	if result.RowCount() != source.RowCount() {
		t.Fatalf("sorted row count = %d, want %d", result.RowCount(), source.RowCount())
	}
	if got := ctx.BytesConsumed(); got != outputBudget.BytesConsumed() {
		t.Fatalf("retained bytes = %d, want output-only %d", got, outputBudget.BytesConsumed())
	}
}

func TestTableSortMultipleCriteriaPreservesStableOrdering(t *testing.T) {
	columns := []TableColumn{{Name: "group"}, {Name: "rank"}, {Name: "id"}}
	rows := []Value{
		mustRecord(t, RecordField{Name: "group", Value: TextValue("A")}, RecordField{Name: "rank", Value: NumberFromInt64(1)}, RecordField{Name: "id", Value: TextValue("first")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("A")}, RecordField{Name: "rank", Value: NumberFromInt64(3)}, RecordField{Name: "id", Value: TextValue("second")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("A")}, RecordField{Name: "rank", Value: NumberFromInt64(3)}, RecordField{Name: "id", Value: TextValue("third")}),
		mustRecord(t, RecordField{Name: "group", Value: TextValue("B")}, RecordField{Name: "rank", Value: NumberFromInt64(2)}, RecordField{Name: "id", Value: TextValue("fourth")}),
	}
	table, err := NewTable(columns, rows)
	if err != nil {
		t.Fatal(err)
	}
	result, err := table.SortBy(NewEvaluationContext(), []SortCriterion{
		{Column: "group"},
		{Column: "rank", Descending: true},
	}, Value{})
	if err != nil {
		t.Fatalf("SortBy: %v", err)
	}
	want := []string{"second", "third", "first", "fourth"}
	for i, expected := range want {
		value, found, fieldErr := result.rows[i].FieldWithContext("id", NewEvaluationContext())
		if fieldErr != nil || !found {
			t.Fatalf("row %d id lookup: found=%t err=%v", i, found, fieldErr)
		}
		if got := value.String(); got != TextValue(expected).String() {
			t.Fatalf("row %d id = %s, want %s", i, got, TextValue(expected).String())
		}
	}
}

