package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestNewTableWithContextBudgetsOwnedCopies(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	columns := []TableColumn{{Name: "id"}}
	rows := []Value{row}

	limited := NewEvaluationContextWithLimits(nil, 10, 175)
	if _, err := newTableWithContext(columns, rows, limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("newTableWithContext error = %v, want byte limit", err)
	}
	// The schema (64) and retained outer row slot (24) are reserved before
	// the normalized record allocation (88) is rejected.
	if got := limited.BytesConsumed(); got != 88 {
		t.Fatalf("rejected constructor consumed %d bytes, want 88", got)
	}

	allowed := NewEvaluationContextWithLimits(nil, 10, 176)
	table, err := newTableWithContext(columns, rows, allowed)
	if err != nil {
		t.Fatalf("newTableWithContext exact budget: %v", err)
	}
	if len(table.columns) != 1 || len(table.rows) != 1 {
		t.Fatalf("constructed table dimensions = %d columns, %d rows", len(table.columns), len(table.rows))
	}
	if got := allowed.BytesConsumed(); got != 176 {
		t.Fatalf("successful constructor consumed %d bytes, want 176", got)
	}
}

func TestNewTableWithContextHonorsCancellationBeforeAllocation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	eval := NewEvaluationContextWithContext(ctx)
	_, err := newTableWithContext([]TableColumn{{Name: "id"}}, nil, eval)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("newTableWithContext error = %v, want context canceled", err)
	}
	if got := eval.BytesConsumed(); got != 0 {
		t.Fatalf("canceled constructor consumed %d bytes, want 0", got)
	}
}
