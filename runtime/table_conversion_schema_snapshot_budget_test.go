package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableToConversionsBudgetSchemaSnapshotBeforeOpening(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func([]Value, *EvaluationContext) (Value, error)
	}{
		{name: "ToRows", call: tableToRows},
		{name: "ToColumns", call: tableToColumns},
	} {
		t.Run(operation.name, func(t *testing.T) {
			typ := nestedBudgetTestType()
			opened := false
			source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
				opened = true
				return &sliceTableIterator{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			ctx := NewEvaluationContextWithLimits(nil, 100, 127)
			_, err = operation.call([]Value{TableValue(source)}, ctx)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("%s error = %v, want byte limit", operation.name, err)
			}
			if opened {
				t.Fatal("conversion opened source iterator before admitting schema snapshot")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("failed conversion retained %d bytes, want complete rollback", got)
			}
		})
	}
}

func TestTableToConversionsReleaseTemporarySchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func([]Value, *EvaluationContext) (Value, error)
		wantBytes int64
	}{
		{name: "ToRows", call: tableToRows, wantBytes: 0},
		{name: "ToColumns", call: tableToColumns, wantBytes: 176},
	} {
		t.Run(operation.name, func(t *testing.T) {
			typ := nestedBudgetTestType()
			source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
				return &sliceTableIterator{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
			result, err := operation.call([]Value{TableValue(source)}, ctx)
			if err != nil {
				t.Fatalf("%s: %v", operation.name, err)
			}
			if result.Kind() != KindList {
				t.Fatalf("%s result kind = %v, want list", operation.name, result.Kind())
			}
			if got := ctx.BytesConsumed(); got != operation.wantBytes {
				t.Fatalf("%s retained %d bytes, want %d after temporary schema release", operation.name, got, operation.wantBytes)
			}
		})
	}
}

func TestTableToConversionsObserveCancellationBeforeSchemaSnapshot(t *testing.T) {
	for _, operation := range []struct {
		name string
		call func([]Value, *EvaluationContext) (Value, error)
	}{
		{name: "ToRows", call: tableToRows},
		{name: "ToColumns", call: tableToColumns},
	} {
		t.Run(operation.name, func(t *testing.T) {
			typ := nestedBudgetTestType()
			opened := false
			source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
				opened = true
				return &sliceTableIterator{}, nil
			})
			if err != nil {
				t.Fatal(err)
			}

			host, cancel := context.WithCancel(context.Background())
			cancel()
			ctx := NewEvaluationContextWithLimits(host, 100, 1<<20)
			_, err = operation.call([]Value{TableValue(source)}, ctx)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("%s error = %v, want context cancellation", operation.name, err)
			}
			if opened {
				t.Fatal("canceled conversion opened source iterator")
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("canceled conversion retained %d bytes, want 0", got)
			}
		})
	}
}
