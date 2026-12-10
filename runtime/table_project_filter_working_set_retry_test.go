package runtime

import (
	"errors"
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

	if _, ok, err := iterator.Next(ctx); ok || err == nil || !errors.Is(err, ErrTableWorkingSetCleanup) || !strings.Contains(err.Error(), "cleanup retry") {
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


func TestProjectFilterCloseRetriesFailedWorkingSetCleanup(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := newTableWorkingSet(ctx)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	inner := &matchingRowsTestIterator{}
	iterator := &projectFilterTableIterator{inner: inner, workingSet: workingSet}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableWorkingSetCleanup) || !strings.Contains(firstErr.Error(), "close cleanup") {
		t.Fatalf("first Close() = %v, want working-set cleanup error", firstErr)
	}
	if !iterator.closed || iterator.workingSet != workingSet {
		t.Fatal("failed Close did not preserve closed state and cleanup owner")
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls = %d, want 1", inner.closeCalls)
	}

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	secondErr := iterator.Close()
	if secondErr == nil || !strings.Contains(secondErr.Error(), "close cleanup") {
		t.Fatalf("second Close() = %v, want cached original cleanup error", secondErr)
	}
	if iterator.workingSet != nil {
		t.Fatal("repeated Close did not release retained working-set owner")
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls after retry = %d, want 1", inner.closeCalls)
	}
}


func TestFilterProjectCloseReportsRetryableWorkingSetCleanupSentinel(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := newTableWorkingSet(ctx)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	inner := &matchingRowsTestIterator{}
	iterator := &filterProjectTableIterator{inner: inner, workingSet: workingSet}

	firstErr := iterator.Close()
	if firstErr == nil || !errors.Is(firstErr, ErrTableWorkingSetCleanup) {
		t.Fatalf("first Close=%v, want ErrTableWorkingSetCleanup", firstErr)
	}
	if iterator.workingSet != workingSet || !iterator.tableIteratorCleanupPending() {
		t.Fatal("failed refund lost the working-set owner")
	}

	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	if err := iterator.Close(); errors.Is(err, ErrTableWorkingSetCleanup) {
		t.Fatalf("successful retry retained active cleanup sentinel: %v", err)
	}
	if iterator.workingSet != nil || iterator.tableIteratorCleanupPending() {
		t.Fatal("successful retry retained cleanup ownership")
	}
	if inner.closeCalls != 1 {
		t.Fatalf("upstream Close calls=%d, want 1", inner.closeCalls)
	}
}


func TestFilterProjectRetriesWorkingSetCleanupBeforeReadingNextRow(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(9)})
	inner := &matchingRowsTestIterator{rows: []Value{row}}
	ctx := NewEvaluationContextWithLimits(nil, 10, 1024)
	workingSet := newTableWorkingSet(ctx)
	if err := workingSet.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(64) {
		t.Fatal("failed to inject byte-accounting inconsistency")
	}
	iterator := &filterProjectTableIterator{inner: inner, workingSet: workingSet}

	if _, ok, err := iterator.Next(ctx); ok || err == nil ||
		!errors.Is(err, ErrTableWorkingSetCleanup) || !strings.Contains(err.Error(), "cleanup retry") {
		t.Fatalf("first Next=(ok=%t, err=%v), want retryable cleanup sentinel", ok, err)
	}
	if iterator.workingSet != workingSet || inner.index != 0 {
		t.Fatalf("failed cleanup lost owner or advanced source: owner=%p index=%d", iterator.workingSet, inner.index)
	}
	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("repair byte accounting: %v", err)
	}
	if _, ok, err := iterator.Next(ctx); err != nil || !ok {
		t.Fatalf("Next after repair=(ok=%t, err=%v), want row", ok, err)
	}
	if iterator.workingSet != nil {
		t.Fatal("successful retry retained working-set owner")
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
