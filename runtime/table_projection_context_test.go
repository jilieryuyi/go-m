package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestContextAwareColumnOperatorsUseCallerRowBudget(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}, RecordField{Name: "value", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: TextValue("b")}, RecordField{Name: "value", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	tests := []struct { name string; run func(*EvaluationContext) (*Table, error) }{
		{name: "rename", run: func(ctx *EvaluationContext) (*Table, error) { return table.RenameColumnsWithContext(ctx, [][2]string{{"key", "name"}}) }},
		{name: "remove", run: func(ctx *EvaluationContext) (*Table, error) { return table.RemoveColumnsWithContext(ctx, []string{"value"}) }},
		{name: "select", run: func(ctx *EvaluationContext) (*Table, error) { return table.SelectColumnsWithContext(ctx, []string{"key"}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
			_, err := tt.run(ctx)
			if !errors.Is(err, ErrEvaluationRowLimit) { t.Fatalf("error = %v, want row limit", err) }
		})
	}
}

func TestContextAwareColumnOperatorsHonorCanceledContext(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: TextValue("a")}),
	})
	if err != nil { t.Fatal(err) }
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithContext(host)
	operations := []struct { name string; run func() (*Table, error) }{
		{name: "rename", run: func() (*Table, error) { return table.RenameColumnsWithContext(ctx, [][2]string{{"key", "name"}}) }},
		{name: "remove", run: func() (*Table, error) { return table.RemoveColumnsWithContext(ctx, []string{"key"}) }},
		{name: "select", run: func() (*Table, error) { return table.SelectColumnsWithContext(ctx, []string{"key"}) }},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			_, err := operation.run()
			if err == nil { t.Fatal("expected cancellation error") }
		})
	}
}


func assertLazyProjectionSchemaOnlyBudget(t *testing.T, ctx *EvaluationContext, result *Table, operation string) {
	t.Helper()
	expected := NewEvaluationContext()
	if err := reserveLazyProjectionSchema(expected, len(result.columns), operation); err != nil {
		t.Fatalf("calculate %s output schema budget: %v", operation, err)
	}
	if got, want := ctx.BytesConsumed(), expected.BytesConsumed(); got != want {
		t.Fatalf("%s retained bytes=%d, want output schema only %d", operation, got, want)
	}
	if got := ctx.RowsConsumed(); got != 0 {
		t.Fatalf("%s construction consumed %d rows, want 0", operation, got)
	}
}

func TestLazyColumnAdaptersReleaseTemporaryInputSnapshot(t *testing.T) {
	source := newBlockingOperatorLazyTable(t)
	operations := []struct {
		name string
		run func(*EvaluationContext) (*Table, error)
	}{
		{name: "rename", run: func(ctx *EvaluationContext) (*Table, error) {
			return source.RenameColumnsWithContext(ctx, [][2]string{{"key", "renamed"}})
		}},
		{name: "remove", run: func(ctx *EvaluationContext) (*Table, error) {
			return source.RemoveColumnsWithContext(ctx, []string{"key"})
		}},
		{name: "select", run: func(ctx *EvaluationContext) (*Table, error) {
			return source.SelectColumnsWithContext(ctx, []string{"key"})
		}},
	}
	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			factory := source.iteratorFactory
			if factory == nil { t.Fatal("blocking lazy source has no iterator factory") }
			sourceOpened := false
			source.iteratorFactory = func() (TableRowIterator, error) {
				sourceOpened = true
				return factory()
			}
			defer func() { source.iteratorFactory = factory }()
			result, err := operation.run(ctx)
			if err != nil { t.Fatal(err) }
			if operation.name == "rename" || operation.name == "select" {
				if sourceOpened { t.Fatalf("%s opened the lazy source during adapter construction", operation.name) }
				// These adapters preserve the unopened lazy source. Source row
				// validation is charged only when the returned iterator consumes
				// rows, so construction retains only the output schema here.
				assertLazyProjectionSchemaOnlyBudget(t, ctx, result, operation.name)
				return
			}
			// RemoveColumns materializes its lazy input before applying the
			// eager projection, so its source validation snapshot is part of
			// the construction-time budget contract.
			assertOnlyOutputTableBudget(t, ctx, source, result, operation.name)
			if operation.name == "remove" && !sourceOpened {
				t.Fatal("RemoveColumns did not open its lazy source before publishing the eager result")
			}
		})
	}
}
