package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A retained snapshot can cross multiple evaluation boundaries, shrink, and
// finally be published. The final Detach must preserve only the latest
// remaining charge in the latest context.
func TestRetainedByteReservationMultiHopPartialRefundThenDetachKeepsLatestOwner(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	middle := NewEvaluationContextWithLimits(nil, 100, 1024)
	current := NewEvaluationContextWithLimits(nil, 100, 1024)
	const unrelatedOrigin int64 = 13
	const unrelatedMiddle int64 = 17
	const unrelatedCurrent int64 = 19
	if err := origin.consumeBytes(unrelatedOrigin); err != nil {
		t.Fatal(err)
	}
	if err := middle.consumeBytes(unrelatedMiddle); err != nil {
		t.Fatal(err)
	}
	if err := current.consumeBytes(unrelatedCurrent); err != nil {
		t.Fatal(err)
	}

	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(160); err != nil {
		t.Fatal(err)
	}
	if err := reservation.Transfer(middle); err != nil {
		t.Fatalf("transfer to middle: %v", err)
	}
	if err := reservation.ReleaseBytes(40); err != nil {
		t.Fatalf("partial refund in middle: %v", err)
	}
	if err := reservation.Transfer(current); err != nil {
		t.Fatalf("transfer to current: %v", err)
	}
	if err := reservation.ReleaseBytes(24); err != nil {
		t.Fatalf("partial refund in current: %v", err)
	}

	const publishedCharge int64 = 96
	if got := reservation.Bytes(); got != publishedCharge {
		t.Fatalf("reservation balance before Detach = %d, want %d", got, publishedCharge)
	}
	if got := origin.BytesConsumed(); got != unrelatedOrigin {
		t.Fatalf("origin bytes = %d, want unrelated %d", got, unrelatedOrigin)
	}
	if got := middle.BytesConsumed(); got != unrelatedMiddle {
		t.Fatalf("middle bytes = %d, want unrelated %d", got, unrelatedMiddle)
	}
	if got, want := current.BytesConsumed(), unrelatedCurrent+publishedCharge; got != want {
		t.Fatalf("current bytes before Detach = %d, want %d", got, want)
	}

	reservation.Detach()
	if got := reservation.Context(); got != nil {
		t.Fatalf("detached token context = %p, want nil", got)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("detached token balance = %d, want 0", got)
	}
	if got, want := current.BytesConsumed(), unrelatedCurrent+publishedCharge; got != want {
		t.Fatalf("current bytes after Detach = %d, want published charge retained at %d", got, want)
	}
	if err := reservation.Transfer(origin); err == nil {
		t.Fatal("detached reservation unexpectedly transferred")
	}
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("detached reservation unexpectedly accepted a new charge")
	}
	reservation.Release()
	if got, want := current.BytesConsumed(), unrelatedCurrent+publishedCharge; got != want {
		t.Fatalf("Release after Detach changed published charge: got %d, want %d", got, want)
	}
	if got := origin.BytesConsumed(); got != unrelatedOrigin {
		t.Fatalf("origin unrelated bytes changed: got %d, want %d", got, unrelatedOrigin)
	}
	if got := middle.BytesConsumed(); got != unrelatedMiddle {
		t.Fatalf("middle unrelated bytes changed: got %d, want %d", got, unrelatedMiddle)
	}
}


// A successful source scan is not a successful materialization when iterator
// cleanup fails. The schema reservation must be rolled back with the result.
func TestMaterializeCloseFailureRollsBackSnapshotReservation(t *testing.T) {
	closeErr := errors.New("materialize close failure")
	var source *countingTableIterator
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		source = &countingTableIterator{closeErr: closeErr}
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Materialize(ctx, 0)
	if snapshot != nil {
		t.Fatalf("Materialize returned snapshot %v after close failure", snapshot)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Materialize error = %v, want close failure", err)
	}
	if source == nil || source.closeCalls != 1 || !source.closed {
		t.Fatalf("source cleanup = %#v, want exactly one Close call", source)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes after failed publication, want reservation rollback to 0", got)
	}
}


// A cleanup panic is equivalent to a failed cleanup for publication: the
// materialized value must not escape and its temporary budget must roll back.
func TestMaterializeClosePanicRollsBackSnapshotReservation(t *testing.T) {
	source := &panicCallbackTableIterator{panicClose: true}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Materialize(ctx, 0)
	if snapshot != nil {
		t.Fatalf("Materialize returned snapshot %v after source Close panic", snapshot)
	}
	if err == nil || !strings.Contains(err.Error(), "table iterator Close panicked: source close exploded") {
		t.Fatalf("Materialize error = %v, want recovered source Close panic", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closeCalls)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes after failed publication, want rollback to 0", got)
	}
}


// Cancellation after a source row has been acquired is the primary failure;
// a subsequent Close failure must be joined without publishing the partial
// snapshot or leaking its reservation.
func TestMaterializeCancellationJoinsCloseFailureAndRollsBack(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeErr := errors.New("materialize cancellation cleanup failure")
	source := &lifecycleTestIterator{
		rows: []Value{row},
		closeErr: closeErr,
		afterNext: cancel,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	eval := NewEvaluationContextWithContext(ctx)
	snapshot, err := table.Materialize(eval, 0)
	if snapshot != nil {
		t.Fatalf("Materialize returned partial snapshot %v after cancellation", snapshot)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Materialize error = %v, want cancellation", err)
	}
	if !errors.Is(err, closeErr) {
		t.Fatalf("Materialize error = %v, want joined Close failure", err)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closeCalls)
	}
	if got := eval.BytesConsumed(); got != 0 {
		t.Fatalf("context retained %d bytes after cancellation, want rollback to 0", got)
	}
}


func TestRetainedByteReservationPartialDetachPreservesRemainingOwner(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 512)
	destination := NewEvaluationContextWithLimits(nil, 100, 512)
	const schemaBytes int64 = 64
	const rowBytes int64 = 96
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(schemaBytes + rowBytes); err != nil {
		t.Fatal(err)
	}
	if err := reservation.DetachBytes(rowBytes); err != nil {
		t.Fatalf("DetachBytes(row): %v", err)
	}
	if got := reservation.Bytes(); got != schemaBytes {
		t.Fatalf("remaining token bytes = %d, want schema bytes %d", got, schemaBytes)
	}
	if got := reservation.Context(); got != origin {
		t.Fatalf("remaining token context = %p, want origin %p", got, origin)
	}
	if got := origin.BytesConsumed(); got != schemaBytes+rowBytes {
		t.Fatalf("origin charge after detach = %d, want unchanged %d", got, schemaBytes+rowBytes)
	}
	if err := reservation.Transfer(destination); err != nil {
		t.Fatalf("Transfer remaining schema charge: %v", err)
	}
	if got := origin.BytesConsumed(); got != rowBytes {
		t.Fatalf("origin charge after transfer = %d, want detached row charge %d", got, rowBytes)
	}
	if got := destination.BytesConsumed(); got != schemaBytes {
		t.Fatalf("destination charge = %d, want schema bytes %d", got, schemaBytes)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("Release remaining schema charge: %v", err)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination charge after Release = %d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != rowBytes {
		t.Fatalf("origin published row charge after Release = %d, want %d", got, rowBytes)
	}
}

func TestRetainedByteReservationDetachBytesRejectsInvalidAmountsAtomically(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 512)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(80); err != nil {
		t.Fatal(err)
	}
	for _, amount := range []int64{-1, 81} {
		if err := reservation.DetachBytes(amount); err == nil {
			t.Fatalf("DetachBytes(%d) unexpectedly succeeded", amount)
		}
		if got := reservation.Bytes(); got != 80 {
			t.Fatalf("token balance after rejected DetachBytes(%d) = %d, want 80", amount, got)
		}
		if got := ctx.BytesConsumed(); got != 80 {
			t.Fatalf("context charge after rejected DetachBytes(%d) = %d, want 80", amount, got)
		}
	}
	if err := reservation.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestRetainedByteReservationDetachBytesOfEntireBalanceClosesToken(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 512)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(32); err != nil {
		t.Fatal(err)
	}
	if err := reservation.DetachBytes(32); err != nil {
		t.Fatal(err)
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatalf("fully detached token still owns state: bytes=%d context=%p", reservation.Bytes(), reservation.Context())
	}
	if got := ctx.BytesConsumed(); got != 32 {
		t.Fatalf("context charge after full detach = %d, want published 32", got)
	}
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("fully detached token unexpectedly accepted Reserve")
	}
	if err := reservation.Transfer(NewEvaluationContext()); err == nil {
		t.Fatal("fully detached token unexpectedly transferred")
	}
}
