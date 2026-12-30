package runtime

import (
	"errors"
	"testing"
)

func TestNewTableWithContextBudgetsOwnedCopies(t *testing.T) {
	// Reverse the input field order so normalization must allocate an owned
	// schema-ordered Record and its temporary Value staging slice.
	row := mustRecord(t,
		RecordField{Name: "second", Value: TextValue("b")},
		RecordField{Name: "first", Value: NumberFromInt64(1)},
	)
	columns := []TableColumn{{Name: "first"}, {Name: "second"}}
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 439)
	if _, err := newTableWithContext(columns, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("newTableWithContext error = %v, want byte limit", err)
	}
	// Two schema reservations (256 bytes), the outer row slot (24 bytes),
	// normalized Record (112 bytes), and peak Value staging (48 bytes) require
	// 440 bytes. Staging is reclaimed after row materialization.
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected constructor retained %d bytes, want complete rollback", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 440)
	table, err := newTableWithContext(columns, rows, allowed)
	if err != nil {
		t.Fatalf("newTableWithContext exact budget: %v", err)
	}
	if len(table.columns) != 2 || len(table.rows) != 1 {
		t.Fatalf("constructed table dimensions = %d columns, %d rows", len(table.columns), len(table.rows))
	}
	// The retained balance includes the detached schema (256 bytes), row
	// slot (24 bytes), and owned normalized Record (112 bytes). Only the
	// temporary 48-byte Value staging slice is refunded before publication.
	if got := allowed.BytesConsumed(); got != 392 {
		t.Fatalf("successful constructor retained %d bytes, want 392 after staging release", got)
	}
}


func TestNewTableFromNormalizedRowsAdoptsRecordsWithoutRechargingSlots(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 127)
	if _, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("normalized constructor error = %v, want bitmap byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("normalized constructor retained %d bytes after bitmap rejection, want rollback", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 128)
	table, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, allowed)
	if err != nil {
		t.Fatalf("normalized constructor exact budget: %v", err)
	}
	if len(table.rows) != 1 || table.rows[0].Kind() != KindRecord {
		t.Fatalf("adopted rows = %#v", table.rows)
	}
	if got := allowed.BytesConsumed(); got != 128 {
		t.Fatalf("normalized constructor consumed %d bytes, want 128 after releasing the validation bitmap", got)
	}
}


func TestNewTableFromNormalizedRowsReusesValidationBitmapBudgetAcrossRows(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	// The schema snapshot consumes 128 bytes and one temporary validation
	// bitmap consumes one more. Both rows must validate under the same 129-byte
	// ceiling because the bitmap is released between rows.
	ctx := NewEvaluationContextWithLimits(nil, 10, 129)
	table, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, ctx)
	if err != nil {
		t.Fatalf("normalized constructor with reusable bitmap budget: %v", err)
	}
	if len(table.rows) != 2 {
		t.Fatalf("adopted row count = %d, want 2", len(table.rows))
	}
	if got := ctx.BytesConsumed(); got != 128 {
		t.Fatalf("retained bytes = %d, want 128 after temporary bitmap release", got)
	}
}

func TestNewTableFromNormalizedRowsRollsBackValidationReservations(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "unexpected", Value: NumberFromInt64(7)})
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	_, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "expected"}}, []Value{row}, ctx)
	if err == nil {
		t.Fatal("normalized constructor unexpectedly accepted an unknown column")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after validation rollback", got)
	}
}


func TestNewTableWithContextRollsBackLateValidationFailure(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "unexpected", Value: NumberFromInt64(1)})
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	_, err := newTableWithContext([]TableColumn{{Name: "expected"}}, []Value{row}, ctx)
	if err == nil {
		t.Fatal("newTableWithContext unexpectedly accepted an unknown column")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after late validation rollback", got)
	}
}

func TestTableFromRecordsRollsBackInvalidExplicitSchema(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	records := ListValue(row)
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)
	_, err := TableFromRecordsValueWithOptions(records, []string{"id", "id"}, true, missingFieldError, ctx)
	if err == nil {
		t.Fatal("Table.FromRecords unexpectedly accepted duplicate schema columns")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 after schema construction rollback", got)
	}
}

func TestTableFromRecordsCanRetryAfterSchemaRollbackOnSameContext(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	records := ListValue(row)
	ctx := NewEvaluationContextWithLimits(nil, 10, 4096)

	if _, err := TableFromRecordsValueWithOptions(records, []string{"id", "id"}, true, missingFieldError, ctx); err == nil {
		t.Fatal("Table.FromRecords unexpectedly accepted duplicate schema columns")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("Table.FromRecords rollback retained %d bytes, want 0", got)
	}
	table, err := TableFromRecordsValueWithOptions(records, []string{"id"}, true, missingFieldError, ctx)
	if err != nil {
		t.Fatalf("Table.FromRecords retry on same context: %v", err)
	}
	if got := table.ColumnNames(); len(got) != 1 || got[0] != "id" {
		t.Fatalf("retry schema = %v, want [id]", got)
	}
}

func TestRecordFieldsViewBorrowsOnlyMaterializedRecordStorage(t *testing.T) {
	record := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(7)},
		RecordField{Name: "label", Value: TextValue("row")},
	)
	view, ok := record.recordFieldsView()
	if !ok {
		t.Fatal("materialized record did not expose an internal read-only field view")
	}
	if len(view) != 2 || cap(view) != cap(record.record) {
		t.Fatalf("view len/cap=%d/%d, want 2/%d", len(view), cap(view), cap(record.record))
	}
	if &view[0] != &record.record[0] {
		t.Fatal("recordFieldsView copied the field backing array")
	}
	if _, ok := (Value{kind: KindRecord, lazyFields: []LazyRecordField{{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
		return NumberFromInt64(7), nil
	})}}}).recordFieldsView(); ok {
		t.Fatal("lazy record unexpectedly exposed materialized field storage")
	}
	if _, ok := (Value{kind: KindText, text: "not a record"}).recordFieldsView(); ok {
		t.Fatal("non-record unexpectedly exposed record field storage")
	}
}

func TestNewTableWithContextUsesOwnedNormalizedRecordStorage(t *testing.T) {
	input := mustRecord(t,
		RecordField{Name: "second", Value: TextValue("b")},
		RecordField{Name: "first", Value: NumberFromInt64(1)},
	)
	table, err := newTableWithContext(
		[]TableColumn{{Name: "first"}, {Name: "second"}},
		[]Value{input},
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("newTableWithContext: %v", err)
	}
	got := table.rows[0]
	if got.kind != KindRecord || got.lazyFields != nil {
		t.Fatalf("normalized row kind/lazy=%v/%t", got.kind, got.lazyFields != nil)
	}
	if len(got.record) != 2 || got.record[0].Name != "first" || got.record[1].Name != "second" {
		t.Fatalf("normalized field order = %#v, want schema order [first second]", got.record)
	}
	if got.record[0].Value.String() != "1" || got.record[1].Value.String() != "\"b\"" {
		t.Fatalf("normalized values = %#v", got.record)
	}
	if &got.record[0] == &input.record[0] {
		t.Fatal("table constructor aliased caller-owned record storage")
	}
}
