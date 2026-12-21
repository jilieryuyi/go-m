package runtime

import (
	"errors"
	"testing"
)

func TestDuplicateColumnBudgetsInputSchemaBeforeIteratorOpen(t *testing.T) {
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
	_, err = tableDuplicateColumn([]Value{TableValue(source), TextValue("payload"), TextValue("copy")}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Table.DuplicateColumn error = %v, want byte limit", err)
	}
	if opened {
		t.Fatal("Table.DuplicateColumn opened source iterator before admitting schema snapshot")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Table.DuplicateColumn retained %d bytes, want 0", got)
	}
}

func TestRenameColumnsBudgetsInputSchemaBeforeIteratorOpen(t *testing.T) {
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
	_, err = source.RenameColumnsWithContext(ctx, [][2]string{{"payload", "renamed"}})
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Table.RenameColumns error = %v, want byte limit", err)
	}
	if opened {
		t.Fatal("Table.RenameColumns opened source iterator before admitting schema snapshot")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Table.RenameColumns retained %d bytes, want 0", got)
	}
}
