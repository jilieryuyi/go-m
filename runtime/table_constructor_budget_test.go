package runtime

import (
	"errors"
	"testing"
)

func TestNewTableWithContextBudgetsOwnedCopies(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	columns := []TableColumn{{Name: "id"}}
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 199)
	if _, err := newTableWithContext(columns, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("newTableWithContext error = %v, want byte limit", err)
	}
	// The schema (64) and retained outer row slot (24) are reserved before
	// the normalized record allocation (88) is rejected.
	if got := limited.BytesConsumed(); got != 88 {
		t.Fatalf("rejected constructor consumed %d bytes, want 200", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 200)
	table, err := newTableWithContext(columns, rows, allowed)
	if err != nil {
		t.Fatalf("newTableWithContext exact budget: %v", err)
	}
	if len(table.columns) != 1 || len(table.rows) != 1 {
		t.Fatalf("constructed table dimensions = %d columns, %d rows", len(table.columns), len(table.rows))
	}
	if got := allowed.BytesConsumed(); got != 176 {
		t.Fatalf("successful constructor consumed %d bytes, want 200", got)
	}
}


func TestNewTableFromNormalizedRowsAdoptsRecordsWithoutRechargingSlots(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 64)
	if _, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("normalized constructor error = %v, want bitmap byte limit", err)
	}
	if got := limited.BytesConsumed(); got != 64 {
		t.Fatalf("normalized constructor consumed %d bytes, want schema reservation only", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 65)
	table, err := newTableFromNormalizedRowsWithContext([]TableColumn{{Name: "id"}}, rows, allowed)
	if err != nil {
		t.Fatalf("normalized constructor exact budget: %v", err)
	}
	if len(table.rows) != 1 || table.rows[0].Kind() != KindRecord {
		t.Fatalf("adopted rows = %#v", table.rows)
	}
	if got := allowed.BytesConsumed(); got != 65 {
		t.Fatalf("normalized constructor consumed %d bytes, want 65", got)
	}
}
