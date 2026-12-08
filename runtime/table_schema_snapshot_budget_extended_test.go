package runtime

import (
	"context"
	"errors"
	"testing"

)

func newExtendedSchemaSnapshotTable(t *testing.T, opened *bool) *Table {
	t.Helper()
	typ := nestedBudgetTestType()
	source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
		if opened != nil { *opened = true }
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	return source
}

func TestAdditionalTableOperatorsBudgetSchemaSnapshotBeforeCopy(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "BufferDelayed", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableBuffer([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t, RecordField{Name: "BufferMode", Value: NumberFromInt64(1)})}, ctx)
			return err
		}},
		{name: "StopFolding", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableStopFolding([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "View", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableView([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t)}, ctx)
			return err
		}},
		{name: "TransformColumnTypes", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.TransformColumnTypesWithCultureLazyWithContext(ctx, nil, "")
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			opened := false
			source := newExtendedSchemaSnapshotTable(t, &opened)
			ctx := NewEvaluationContextWithLimits(nil, 100, 127)
			err := operation.call(ctx, source)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("%s error = %v, want byte limit", operation.name, err)
			}
			if opened {
				t.Fatalf("%s opened the source iterator while only cloning schema", operation.name)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after rejected snapshot, want 0", operation.name, got)
			}
		})
	}
}

func TestAdditionalTableOperatorsReleaseTemporarySchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "BufferDelayed", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableBuffer([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t, RecordField{Name: "BufferMode", Value: NumberFromInt64(1)})}, ctx)
			return err
		}},
		{name: "StopFolding", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableStopFolding([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "View", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableView([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t)}, ctx)
			return err
		}},
		{name: "TransformColumnTypes", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.TransformColumnTypesWithCultureLazyWithContext(ctx, nil, "")
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			source := newExtendedSchemaSnapshotTable(t, nil)
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if err := operation.call(ctx, source); err != nil {
				t.Fatalf("%s: %v", operation.name, err)
			}
			if got := ctx.BytesConsumed(); got != 48 {
				t.Fatalf("%s retained %d bytes, want 48 bytes for published output schema", operation.name, got)
			}
		})
	}
}

func TestAdditionalTableOperatorsObserveCancellationAfterSchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "BufferDelayed", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableBuffer([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t, RecordField{Name: "BufferMode", Value: NumberFromInt64(1)})}, ctx)
			return err
		}},
		{name: "StopFolding", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableStopFolding([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "View", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableView([]Value{TableValue(table), mustBuildSchemaSnapshotRecord(t)}, ctx)
			return err
		}},
		{name: "TransformColumnTypes", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.TransformColumnTypesWithCultureLazyWithContext(ctx, nil, "")
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			opened := false
			source := newExtendedSchemaSnapshotTable(t, &opened)
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			wrapped := &cancelOnSecondContextErr{Context: host, cancel: cancel}
			ctx := NewEvaluationContextWithLimits(wrapped, 100, 1<<20)
			err := operation.call(ctx, source)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s error = %v, want cancellation after schema snapshot", operation.name, err)
			}
			if opened {
				t.Fatalf("%s opened source iterator after cancellation", operation.name)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after cancellation, want 0", operation.name, got)
			}
		})
	}
}

func mustBuildSchemaSnapshotRecord(t *testing.T, fields ...RecordField) Value {
	t.Helper()
	value, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	return value
}

