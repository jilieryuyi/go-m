package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestTableToListBudgetsSchemaSnapshotBeforeOpeningIterator(t *testing.T) {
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
	_, err = tableToList([]Value{TableValue(source)}, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Table.ToList error = %v, want byte limit", err)
	}
	if opened {
		t.Fatal("Table.ToList opened source iterator before admitting schema snapshot")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Table.ToList retained %d bytes, want 0", got)
	}
}

func TestTableToListReleasesTemporarySchemaSnapshot(t *testing.T) {
	typ := nestedBudgetTestType()
	source, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 1<<20)
	result, err := tableToList([]Value{TableValue(source)}, ctx)
	if err != nil {
		t.Fatalf("Table.ToList: %v", err)
	}
	if result.Kind() != KindList {
		t.Fatalf("Table.ToList result kind = %v, want list", result.Kind())
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("empty Table.ToList retained %d bytes, want 0 after staging release", got)
	}
}

func TestTableToListObservesCancellationAfterSchemaSnapshot(t *testing.T) {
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
	defer cancel()
	wrapped := &cancelOnSecondContextErr{Context: host, cancel: cancel}
	ctx := NewEvaluationContextWithLimits(wrapped, 100, 1<<20)
	_, err = tableToList([]Value{TableValue(source)}, ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Table.ToList error = %v, want cancellation after schema snapshot", err)
	}
	if opened {
		t.Fatal("canceled Table.ToList opened source iterator")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("canceled Table.ToList retained %d bytes, want 0", got)
	}
}
