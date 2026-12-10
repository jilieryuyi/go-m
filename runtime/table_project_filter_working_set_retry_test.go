package runtime

import (
	"strings"
	"testing"
)

func TestProjectFilterRetriesWorkingSetCleanupBeforeReadingNextRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := newTableWorkingSet(ctx)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	// Simulate an accounting inconsistency so the first cleanup attempt cannot
	// refund the reservation. The iterator must retain the owner for retry.
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	iterator := &projectFilterTableIterator{
		inner: inner,
		names: []string{"id"},
		workingSet: workingSet,
	}

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next() = (ok=%v, err=%v), want retryable workspace cleanup error", ok, err)
	}
	if iterator.workingSet != workingSet {
		t.Fatal("iterator discarded the working-set owner after failed cleanup")
	}
	if inner.index != 0 {
		t.Fatalf("source advanced to %d before workspace cleanup succeeded", inner.index)
	}

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	projected, ok, err := iterator.Next(ctx)
	if err != nil || !ok {
		t.Fatalf("Next() after cleanup repair = (ok=%v, err=%v), want projected row", ok, err)
	}
	if iterator.workingSet != nil {
		t.Fatal("iterator retained working-set owner after successful cleanup")
	}
	id, found := projected.Field("id")
	if !found || id.String() != "7" {
		t.Fatalf("projected id = %v, found=%v, want 7", id, found)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
