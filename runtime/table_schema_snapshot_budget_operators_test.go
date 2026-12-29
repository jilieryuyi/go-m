package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestAdditionalProjectionOperatorsBudgetInputSchemaBeforeCopy(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "AddIndexColumn", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.AddIndexColumn(ctx, "index", 0, 1)
			return err
		}},
		{name: "ExpandListColumn", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableExpandListColumn([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillDown", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillDown([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillUp", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillUp([]Value{TableValue(table), TextValue("payload")}, ctx)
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
				t.Fatalf("%s opened the source iterator while cloning schema", operation.name)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("%s retained %d bytes after rejected snapshot, want 0", operation.name, got)
			}
		})
	}
}

func TestAdditionalProjectionOperatorsReleaseTemporarySchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		wantBytes int64
		call func(*EvaluationContext, *Table) error
	}{
		{name: "AddIndexColumn", wantBytes: 96, call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.AddIndexColumn(ctx, "index", 0, 1)
			return err
		}},
		{name: "ExpandListColumn", wantBytes: 48, call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableExpandListColumn([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillDown", wantBytes: 48, call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillDown([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillUp", wantBytes: 48, call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillUp([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			source := newExtendedSchemaSnapshotTable(t, nil)
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			if err := operation.call(ctx, source); err != nil {
				t.Fatalf("%s: %v", operation.name, err)
			}
			if got := ctx.BytesConsumed(); got != operation.wantBytes {
				t.Fatalf("%s retained %d bytes, want %d for published output schema", operation.name, got, operation.wantBytes)
			}
		})
	}
}

func TestAdditionalProjectionOperatorsObserveCancellationAfterSchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func(*EvaluationContext, *Table) error
	}{
		{name: "AddIndexColumn", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := table.AddIndexColumn(ctx, "index", 0, 1)
			return err
		}},
		{name: "ExpandListColumn", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableExpandListColumn([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillDown", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillDown([]Value{TableValue(table), TextValue("payload")}, ctx)
			return err
		}},
		{name: "FillUp", call: func(ctx *EvaluationContext, table *Table) error {
			_, err := tableFillUp([]Value{TableValue(table), TextValue("payload")}, ctx)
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
