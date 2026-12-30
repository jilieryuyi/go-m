package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestHeaderAndRowOperatorsBudgetInputSchemaBeforeIteratorOpen(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "PromoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tablePromoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "DemoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableDemoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "RemoveRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.RemoveRowsLazyWithContext(ctx, 0, 1)
			return err
		}},
		{name: "ReverseRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.ReverseRowsLazyWithContext(ctx)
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
				t.Fatalf("%s opened the source iterator before admitting its schema snapshot", operation.name)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after rejected snapshot, want 0", operation.name, got)
			}
		})
	}
}

func TestHeaderAndRowOperatorsReleaseTemporarySchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "PromoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tablePromoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "DemoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableDemoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "RemoveRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.RemoveRowsLazyWithContext(ctx, 0, 1)
			return err
		}},
		{name: "ReverseRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.ReverseRowsLazyWithContext(ctx)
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
				t.Fatalf("%s retained %d bytes, want 48 for output schema", operation.name, got)
			}
		})
	}
}

func TestHeaderAndRowOperatorsObserveCancellationAfterSchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "PromoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tablePromoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "DemoteHeaders", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableDemoteHeaders([]Value{TableValue(table)}, ctx)
			return err
		}},
		{name: "RemoveRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.RemoveRowsLazyWithContext(ctx, 0, 1)
			return err
		}},
		{name: "ReverseRows", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.ReverseRowsLazyWithContext(ctx)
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
