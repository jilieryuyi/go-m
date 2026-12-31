package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableSchemaBudgetsNestedInputSnapshotBeforeCopy(t *testing.T) {
	typ := nestedBudgetTestType()
	source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 127)
	_, err = tableSchema([]Value{TableValue(source)}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Table.Schema error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Table.Schema retained %d bytes, want complete rollback", got)
	}
}

func TestTableSchemaReleasesTemporaryInputSnapshotBudget(t *testing.T) {
	typ := nestedBudgetTestType()
	source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableSchema([]Value{TableValue(source)}, ctx)
	if err != nil { t.Fatalf("Table.Schema: %v", err) }
	if result.Kind() != KindTable {
		t.Fatalf("Table.Schema returned %v, want table", result.Kind())
	}
	// Temporary source-schema staging is released after the output table
	// publishes its independently owned schema and rows.
	if got := ctx.BytesConsumed(); got <= 0 {
		t.Fatalf("Table.Schema retained bytes = %d, want output ownership to remain charged", got)
	}
}
func TestTableSchemaObservesCancellationBeforeSnapshot(t *testing.T) {
	source, err := NewLazyTable(nil, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)

	_, err = tableSchema([]Value{TableValue(source)}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Table.Schema error = %v, want context cancellation", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled Table.Schema retained %d bytes, want 0", got)
	}
}

func TestTableSchemaDoesNotOpenSourceIterator(t *testing.T) {
	opened := false
	source, err := NewLazyTable([]TableColumn{{Name: "value", TypeName: "text"}}, func() (TableRowIterator, error) {
		opened = true
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := tableSchema([]Value{TableValue(source)}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("Table.Schema: %v", err)
	}
	if result.Kind() != KindTable {
		t.Fatalf("Table.Schema returned %v, want table", result.Kind())
	}
	if opened {
		t.Fatal("Table.Schema opened the source row iterator")
	}
}
