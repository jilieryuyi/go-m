package runtime

import (
	"strings"
	"testing"
)

func injectWorkingSetReleaseFailure(t *testing.T, context *EvaluationContext) *tableWorkingSet {
	t.Helper()
	workingSet := newTableWorkingSet(context)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !context.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	return workingSet
}

func repairWorkingSetReleaseFailure(t *testing.T, context *EvaluationContext) {
	t.Helper()
	if err := context.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
}

func TestFilterProjectRetriesWorkingSetCleanupBeforeSourceAdvance(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	iterator := &filterProjectTableIterator{
		inner: inner,
		names: []string{"id"},
		workingSet: workingSet,
	}

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next() = (ok=%v, err=%v), want cleanup retry error", ok, err)
	}
	if iterator.workingSet != workingSet || inner.index != 0 {
		t.Fatal("failed cleanup lost owner or advanced source")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	got, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next() after repair = (ok=%v, err=%v), want row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "9" {
		t.Fatalf("projected id = %v, found=%v, want 9", id, found)
	}
	if iterator.workingSet != nil {
		t.Fatal("working-set owner remains after successful retry")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTransformIteratorRetriesWorkingSetCleanupBeforeSourceAdvance(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(11)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := injectWorkingSetReleaseFailure(t, ctx)
	iterator := &transformTableIterator{
		inner: inner,
		label: "test transform",
		transform: func(value Value, _ *EvaluationContext) (Value, error) { return value, nil },
		workingSet: workingSet,
	}

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next() = (ok=%v, err=%v), want cleanup retry error", ok, err)
	}
	if iterator.workingSet != workingSet || inner.index != 0 {
		t.Fatal("failed cleanup lost owner or advanced source")
	}

	repairWorkingSetReleaseFailure(t, ctx)
	got, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next() after repair = (ok=%v, err=%v), want transformed row", ok, err)
	}
	id, found := got.Field("id")
	if !found || id.String() != "11" {
		t.Fatalf("transformed id = %v, found=%v, want 11", id, found)
	}
	if iterator.workingSet != nil {
		t.Fatal("working-set owner remains after successful retry")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
