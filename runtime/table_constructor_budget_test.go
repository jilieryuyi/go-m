package runtime

import (
	"errors"
	"testing"
)

func TestNewTableWithContextBudgetsOwnedCopies(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	columns := []TableColumn{{Name: "id"}}
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 263)
	if _, err := newTableWithContext(columns, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("newTableWithContext error = %v, want byte limit", err)
	}
	// Two schema reservations, the outer row slot, normalized Record, and
	// peak Value staging fit; staging is reclaimed after row materialization.
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("rejected constructor retained %d bytes, want complete rollback", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 264)
	table, err := newTableWithContext(columns, rows, allowed)
	if err != nil {
		t.Fatalf("newTableWithContext exact budget: %v", err)
	}
	if len(table.columns) != 1 || len(table.rows) != 1 {
		t.Fatalf("constructed table dimensions = %d columns, %d rows", len(table.columns), len(table.rows))
	}
	if got := allowed.BytesConsumed(); got != 240 {
		t.Fatalf("successful constructor retained %d bytes, want 240 after staging release", got)
	}
}


func TestNewTableFromNormalizedRowsAdoptsRecordsWithoutRechargingSlots(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 128)
	if _, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("normalized constructor error = %v, want bitmap byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("normalized constructor retained %d bytes after bitmap rejection, want rollback", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 129)
	table, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, allowed)
	if err != nil {
		t.Fatalf("normalized constructor exact budget: %v", err)
	}
	if len(table.rows) != 1 || table.rows[0].Kind() != KindRecord {
		t.Fatalf("adopted rows = %#v", table.rows)
	}
	if got := allowed.BytesConsumed(); got != 129 {
		t.Fatalf("normalized constructor consumed %d bytes, want 129", got)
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
