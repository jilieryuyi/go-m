package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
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

type cancelAfterHostContextCheck struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func (c *cancelAfterHostContextCheck) Err() error {
	c.checks++
	if c.checks == 2 {
		c.cancel()
	}
	return c.Context.Err()
}

func (c *cancelAfterHostContextCheck) Deadline() (time.Time, bool) {
	return c.Context.Deadline()
}

func (c *cancelAfterHostContextCheck) Done() <-chan struct{} {
	return c.Context.Done()
}

func (c *cancelAfterHostContextCheck) Value(key any) any {
	return c.Context.Value(key)
}

func TestTableSchemaObservesCancellationWhileBuildingRows(t *testing.T) {
	source, err := NewLazyTable([]TableColumn{
		{Name: "first", TypeName: "text"},
		{Name: "second", TypeName: "number"},
	}, func() (TableRowIterator, error) {
		t.Fatal("Table.Schema must not open the source row iterator")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	host = &cancelAfterHostContextCheck{Context: host, cancel: cancel}
	ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)

	_, err = tableSchema([]Value{TableValue(source)}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Table.Schema error = %v, want cancellation during row construction", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled Table.Schema retained %d bytes, want 0", got)
	}
}
