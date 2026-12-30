package runtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestRetainedByteReservationReleaseIsScopedAndIdempotent(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if err := ctx.consumeBytes(32); err != nil { t.Fatal(err) }
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.ReserveSchema(2, "test schema"); err != nil { t.Fatal(err) }
	if err := reservation.Reserve(24); err != nil { t.Fatal(err) }
	if got := reservation.Bytes(); got != 152 {
		t.Fatalf("owned reservation bytes = %d, want 152", got)
	}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); reservation.Release() }()
	}
	wg.Wait()
	reservation.Release()
	if got := ctx.BytesConsumed(); got != 32 {
		t.Fatalf("context bytes after concurrent release = %d, want unrelated 32", got)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("released reservation bytes = %d, want 0", got)
	}
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("released reservation unexpectedly accepted another charge")
	}
}

func TestMaterializeWithReservationRollsBackPartialSnapshotOnFailure(t *testing.T) {
	table := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if snapshot, reservation, err := table.materializeWithReservation(ctx, 1); err == nil {
		t.Fatalf("materialize with row cap returned snapshot %v and reservation %v; want limit error", snapshot, reservation)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("partial materialization retained %d bytes after rollback, want 0", got)
	}
}

func TestMaterializeWithReservationReturnsExactSnapshotOwner(t *testing.T) {
	table := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	if err := ctx.consumeBytes(40); err != nil { t.Fatal(err) }
	snapshot, reservation, err := table.materializeWithReservation(ctx, 0)
	if err != nil { t.Fatal(err) }
	if snapshot == nil || reservation == nil {
		t.Fatal("successful materialization must return both snapshot and reservation")
	}
	if got := reservation.Bytes(); got != 88 {
		t.Fatalf("snapshot reservation = %d, want schema 64 + row slot 24", got)
	}
	reservation.Release()
	if got := ctx.BytesConsumed(); got != 40 {
		t.Fatalf("bytes after releasing snapshot = %d, want unrelated 40", got)
	}
}


func TestRetainedByteReservationSupportsPartialRefund(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(128); err != nil { t.Fatal(err) }
	if err := reservation.ReleaseBytes(96); err != nil { t.Fatal(err) }
	if got := reservation.Bytes(); got != 32 { t.Fatalf("owned bytes=%d, want 32", got) }
	if got := ctx.BytesConsumed(); got != 32 { t.Fatalf("context bytes=%d, want 32", got) }
	if err := reservation.ReleaseBytes(33); err == nil { t.Fatal("oversized partial refund unexpectedly succeeded") }
	if got := reservation.Bytes(); got != 32 { t.Fatalf("failed refund changed owner balance to %d", got) }
	if err := reservation.Reserve(16); err != nil { t.Fatal(err) }
	reservation.Release()
	if got := ctx.BytesConsumed(); got != 0 { t.Fatalf("bytes after final release=%d, want 0", got) }
}


func TestRetainedByteReservationsConcurrentOwnersRemainIsolated(t *testing.T) {
	const owners = 64
	const perOwner int64 = 128
	const partialRefund int64 = 48
	ctx := NewEvaluationContextWithLimits(nil, 1000, 1<<20)
	const unrelated int64 = 37
	if err := ctx.consumeBytes(unrelated); err != nil { t.Fatal(err) }

	reservations := make([]*retainedByteReservation, owners)
	for i := range reservations {
		reservations[i] = newRetainedByteReservation(ctx)
	}
	runConcurrent := func(fn func(int)) {
		t.Helper()
		var wg sync.WaitGroup
		for i := 0; i < owners; i++ {
			wg.Add(1)
			go func(i int) { defer wg.Done(); fn(i) }(i)
		}
		wg.Wait()
	}

	runConcurrent(func(i int) {
		if err := reservations[i].Reserve(perOwner); err != nil {
			t.Errorf("owner %d Reserve: %v", i, err)
		}
	})
	wantTotal := unrelated + owners*perOwner
	if got := ctx.BytesConsumed(); got != wantTotal {
		t.Fatalf("bytes after concurrent reserve = %d, want %d", got, wantTotal)
	}

	runConcurrent(func(i int) {
		if err := reservations[i].ReleaseBytes(partialRefund); err != nil {
			t.Errorf("owner %d partial refund: %v", i, err)
		}
	})
	wantTotal -= owners*partialRefund
	if got := ctx.BytesConsumed(); got != wantTotal {
		t.Fatalf("bytes after concurrent partial refunds = %d, want %d", got, wantTotal)
	}
	for i, reservation := range reservations {
		if got, want := reservation.Bytes(), perOwner-partialRefund; got != want {
			t.Fatalf("owner %d balance = %d, want %d", i, got, want)
		}
	}

	runConcurrent(func(i int) { reservations[i].Release() })
	wantTotal = unrelated
	if got := ctx.BytesConsumed(); got != wantTotal {
		t.Fatalf("bytes after concurrent owner release = %d, want unrelated %d", got, wantTotal)
	}
	for i, reservation := range reservations {
		reservation.Release()
		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("owner %d balance after repeated release = %d, want 0", i, got)
		}
		if err := reservation.Reserve(1); err == nil {
			t.Fatalf("owner %d accepted a reservation after release", i)
		}
	}
	if got := ctx.BytesConsumed(); got != unrelated {
		t.Fatalf("repeated release changed unrelated budget: got %d, want %d", got, unrelated)
	}
}


func TestRetainedByteReservationZeroByteOperationsRespectLifecycle(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(0); err != nil {
		t.Fatalf("zero-byte Reserve on active token: %v", err)
	}
	if err := reservation.ReleaseBytes(0); err != nil {
		t.Fatalf("zero-byte refund on active token: %v", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("zero-byte operations charged %d bytes, want 0", got)
	}
	if err := reservation.Reserve(32); err != nil { t.Fatal(err) }
	reservation.Release()
	if err := reservation.Reserve(0); err == nil {
		t.Fatal("zero-byte Reserve unexpectedly succeeded after release")
	}
	if err := reservation.ReleaseBytes(0); err == nil {
		t.Fatal("zero-byte refund unexpectedly succeeded after release")
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("released token owns %d bytes, want 0", got)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("released token left %d context bytes, want 0", got)
	}
}


func TestRetainedByteReservationConcurrentLifecycleLinearization(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, 256)
		reservation := newRetainedByteReservation(ctx)
		if err := reservation.Reserve(64); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_ = reservation.ReleaseBytes(16)
		}()
		go func() {
			defer wg.Done()
			<-start
			reservation.Release()
		}()
		close(start)
		wg.Wait()

		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d bytes owned after refund/release race = %d, want 0", round, got)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("round %d context bytes after refund/release race = %d, want 0", round, got)
		}
		if err := reservation.Reserve(1); err == nil {
			t.Fatalf("round %d released token accepted a reservation", round)
		}

		// A fresh token exercises the opposite race: Reserve either commits
		// before Release and is refunded by it, or observes the released state.
		next := newRetainedByteReservation(ctx)
		start = make(chan struct{})
		var reserveErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			reserveErr = next.Reserve(8)
		}()
		go func() {
			defer wg.Done()
			<-start
			next.Release()
		}()
		close(start)
		wg.Wait()

		if got := next.Bytes(); got != 0 {
			t.Fatalf("round %d bytes owned after reserve/release race = %d, want 0 (Reserve error: %v)", round, got, reserveErr)
		}
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("round %d context bytes after reserve/release race = %d, want 0", round, got)
		}
		if reserveErr == nil {
			if err := next.Reserve(1); err == nil {
				t.Fatalf("round %d token accepted a reservation after successful raced Reserve and Release", round)
			}
		}
	}
}

// A failed Transfer must be transactional: the origin keeps both the
// charge and ownership, and the token remains usable for later operations.
func TestRetainedByteReservationFailedTransferPreservesOrigin(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 256)
	destination := NewEvaluationContextWithLimits(nil, 100, 63)
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
	if err := origin.consumeBytes(17); err != nil { t.Fatal(err) }

	if err := reservation.Transfer(destination); err == nil {
		t.Fatal("Transfer unexpectedly succeeded with an insufficient destination budget")
	}
	if got := reservation.Context(); got != origin {
		t.Fatalf("owner after failed Transfer = %p, want origin %p", got, origin)
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("token balance after failed Transfer = %d, want 64", got)
	}
	if got, want := origin.BytesConsumed(), int64(81); got != want {
		t.Fatalf("origin bytes after failed Transfer = %d, want %d", got, want)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination bytes after failed Transfer = %d, want 0", got)
	}

	// The failed attempt must not poison the token: it can still reserve more
	// in the origin and later release only its own balance.
	if err := reservation.Reserve(8); err != nil { t.Fatalf("Reserve after failed Transfer: %v", err) }
	reservation.Release()
	if got, want := origin.BytesConsumed(), int64(17); got != want {
		t.Fatalf("origin bytes after token release = %d, want unrelated 17", got)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination bytes after token release = %d, want 0", got)
	}
}

// A successful transfer followed by a failed second transfer must preserve
// the first destination as the sole charged owner.
func TestRetainedByteReservationFailedSecondTransferPreservesCurrentOwner(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 256)
	first := NewEvaluationContextWithLimits(nil, 100, 256)
	second := NewEvaluationContextWithLimits(nil, 100, 31)
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(96); err != nil { t.Fatal(err) }
	if err := reservation.Transfer(first); err != nil { t.Fatalf("first Transfer: %v", err) }
	if err := reservation.Transfer(second); err == nil {
		t.Fatal("second Transfer unexpectedly succeeded with an insufficient destination budget")
	}
	if got := reservation.Context(); got != first {
		t.Fatalf("owner after failed second Transfer = %p, want first destination %p", got, first)
	}
	if got := reservation.Bytes(); got != 96 { t.Fatalf("owned bytes = %d, want 96", got) }
	if got := origin.BytesConsumed(); got != 0 { t.Fatalf("origin bytes = %d, want 0", got) }
	if got := first.BytesConsumed(); got != 96 { t.Fatalf("first destination bytes = %d, want 96", got) }
	if got := second.BytesConsumed(); got != 0 { t.Fatalf("second destination bytes = %d, want 0", got) }
	reservation.Release()
	if got := first.BytesConsumed(); got != 0 { t.Fatalf("first destination after release = %d, want 0", got) }
}


// Transfer and Release race for the same token. Regardless of which
// operation linearizes first, no context may retain a charge after Release
// has completed.
func TestRetainedByteReservationConcurrentTransferAndRelease(t *testing.T) {
	const rounds = 256
	const charge int64 = 96
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 10, 256)
		destination := NewEvaluationContextWithLimits(nil, 10, 256)
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(charge); err != nil {
			t.Fatalf("round %d Reserve: %v", round, err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var transferErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			transferErr = reservation.Transfer(destination)
		}()
		go func() {
			defer wg.Done()
			<-start
			reservation.Release()
		}()
		close(start)
		wg.Wait()

		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d token owns %d bytes after Release, want 0 (Transfer error: %v)", round, got, transferErr)
		}
		if got := reservation.Context(); got != nil {
			t.Fatalf("round %d token retains context %p after Release", round, got)
		}
		if got := origin.BytesConsumed(); got != 0 {
			t.Fatalf("round %d origin retains %d bytes after Release, want 0", round, got)
		}
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("round %d destination retains %d bytes after Release, want 0", round, got)
		}
		if err := reservation.Reserve(1); err == nil {
			t.Fatalf("round %d released token accepted a new reservation", round)
		}
	}
}

// Detach and Release have intentionally different ownership outcomes. If
// Release wins, the charge is refunded; if Detach wins, the charge becomes
// caller-owned. Neither ordering may leave a live token behind.
func TestRetainedByteReservationConcurrentDetachAndRelease(t *testing.T) {
	const rounds = 256
	const charge int64 = 72
	for round := 0; round < rounds; round++ {
		ctx := NewEvaluationContextWithLimits(nil, 10, 256)
		reservation := newRetainedByteReservation(ctx)
		if err := reservation.Reserve(charge); err != nil {
			t.Fatalf("round %d Reserve: %v", round, err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); <-start; reservation.Detach() }()
		go func() { defer wg.Done(); <-start; reservation.Release() }()
		close(start)
		wg.Wait()

		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d token owns %d bytes after Detach/Release, want 0", round, got)
		}
		if got := reservation.Context(); got != nil {
			t.Fatalf("round %d token retains context %p after Detach/Release", round, got)
		}
		if got := ctx.BytesConsumed(); got != 0 && got != charge {
			t.Fatalf("round %d context charge = %d, want either refunded 0 or detached %d", round, got, charge)
		}
		if err := reservation.Reserve(1); err == nil {
			t.Fatalf("round %d detached/released token accepted a new reservation", round)
		}
	}
}


func TestRetainedByteReservationDetachPreservesChargeWithoutOwner(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(72); err != nil { t.Fatal(err) }
	reservation.Detach()
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("context bytes after Detach = %d, want emitted-value charge 72", got)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("detached token owns %d bytes, want 0", got)
	}
	reservation.Release()
	if got := ctx.BytesConsumed(); got != 72 {
		t.Fatalf("Release after Detach refunded caller-owned bytes: got %d, want 72", got)
	}
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("detached token unexpectedly accepted another reservation")
	}
}



// Materialize does not return its reservation token, so it must detach the
// charge to the enclosing evaluation result instead of abandoning a live token.
func TestMaterializeDetachesSnapshotReservationCharge(t *testing.T) {
	table := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Materialize(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil {
		t.Fatal("Materialize returned a nil snapshot")
	}
	if got, want := ctx.BytesConsumed(), int64(88); got != want {
		t.Fatalf("context retained bytes after Materialize = %d, want detached schema+row charge %d", got, want)
	}

	// The public API intentionally exposes no token that could later refund
	// this output snapshot's charge. A second snapshot must be charged in full.
	second, err := table.Materialize(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if second == nil {
		t.Fatal("second Materialize returned a nil snapshot")
	}
	if got, want := ctx.BytesConsumed(), int64(176); got != want {
		t.Fatalf("context retained bytes after second Materialize = %d, want %d", got, want)
	}
}


// Buffer is the public eager-materialization alias and must use the same
// detached output-charge ownership boundary as Materialize.
func TestTableBufferDetachesSnapshotReservationCharge(t *testing.T) {
	table := joinTestTable(t, []TableColumn{{Name: "id"}},
		joinTestNumberRow(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	)
	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	snapshot, err := table.Buffer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil {
		t.Fatal("Buffer returned a nil snapshot")
	}
	if got, want := ctx.BytesConsumed(), int64(88); got != want {
		t.Fatalf("context retained bytes after Buffer = %d, want detached schema+row charge %d", got, want)
	}
}


// A retained allocation may outlive several evaluation calls. Successful
// transfers must move the exact charge each time, while a later failed hop
// must leave the most recent owner untouched.
func TestRetainedByteReservationMultiHopTransferKeepsLatestOwner(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	middle := NewEvaluationContextWithLimits(nil, 100, 1024)
	current := NewEvaluationContextWithLimits(nil, 100, 1024)
	undersized := NewEvaluationContextWithLimits(nil, 100, 63)
	const unrelatedOrigin int64 = 11
	const unrelatedMiddle int64 = 17
	const unrelatedCurrent int64 = 23
	if err := origin.consumeBytes(unrelatedOrigin); err != nil { t.Fatal(err) }
	if err := middle.consumeBytes(unrelatedMiddle); err != nil { t.Fatal(err) }
	if err := current.consumeBytes(unrelatedCurrent); err != nil { t.Fatal(err) }

	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(64); err != nil { t.Fatal(err) }
	if err := reservation.Transfer(middle); err != nil { t.Fatalf("first transfer: %v", err) }
	if err := reservation.Transfer(current); err != nil { t.Fatalf("second transfer: %v", err) }

	if got := reservation.Context(); got != current {
		t.Fatalf("owner after two successful transfers = %p, want current %p", got, current)
	}
	if got := origin.BytesConsumed(); got != unrelatedOrigin {
		t.Fatalf("origin bytes after transfers=%d, want unrelated %d", got, unrelatedOrigin)
	}
	if got := middle.BytesConsumed(); got != unrelatedMiddle {
		t.Fatalf("middle bytes after transfers=%d, want unrelated %d", got, unrelatedMiddle)
	}
	if got, want := current.BytesConsumed(), unrelatedCurrent+64; got != want {
		t.Fatalf("current bytes after transfers=%d, want %d", got, want)
	}

	if err := reservation.Transfer(undersized); err == nil {
		t.Fatal("transfer to undersized fourth context unexpectedly succeeded")
	}
	if got := reservation.Context(); got != current {
		t.Fatalf("owner after failed transfer = %p, want current %p", got, current)
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("reservation balance after failed transfer=%d, want 64", got)
	}
	if got := current.BytesConsumed(); got != unrelatedCurrent+64 {
		t.Fatalf("current owner charge after failed transfer=%d, want %d", got, unrelatedCurrent+64)
	}
	if got := undersized.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context charge after failed transfer=%d, want 0", got)
	}

	reservation.Release()
	if got := current.BytesConsumed(); got != unrelatedCurrent {
		t.Fatalf("current bytes after Release=%d, want unrelated %d", got, unrelatedCurrent)
	}
	if got := origin.BytesConsumed(); got != unrelatedOrigin {
		t.Fatalf("origin unrelated bytes changed after Release: got %d want %d", got, unrelatedOrigin)
	}
	if got := middle.BytesConsumed(); got != unrelatedMiddle {
		t.Fatalf("middle unrelated bytes changed after Release: got %d want %d", got, unrelatedMiddle)
	}
	if got := undersized.BytesConsumed(); got != 0 {
		t.Fatalf("undersized context retained %d bytes after Release, want 0", got)
	}
}


// Transfer and Release may be invoked by independent result-lifecycle paths.
// The reservation mutex must make the winner authoritative: a concurrent
// release refunds the charge from whichever context currently owns it.
func TestRetainedByteReservationConcurrentTransferAndReleaseAreBalanced(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 4096)
	destinations := make([]*EvaluationContext, 8)
	for i := range destinations {
		destinations[i] = NewEvaluationContextWithLimits(nil, 100, 4096)
	}
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(256); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, destination := range destinations {
		destination := destination
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = reservation.Transfer(destination)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		reservation.Release()
	}()
	close(start)
	wg.Wait()

	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("reservation retained %d bytes after concurrent lifecycle operations, want 0", got)
	}
	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context retained %d bytes, want 0", got)
	}
	for i, destination := range destinations {
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("destination %d retained %d bytes, want 0", i, got)
		}
	}
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("released reservation unexpectedly accepted a new charge")
	}
}


// Concurrent transfers without Release must leave the complete reservation
// charged to exactly one destination, never duplicated or partially refunded.
func TestRetainedByteReservationConcurrentTransfersKeepSingleOwner(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 4096)
	destinations := make([]*EvaluationContext, 12)
	for i := range destinations {
		destinations[i] = NewEvaluationContextWithLimits(nil, 100, 4096)
	}
	reservation := newRetainedByteReservation(origin)
	const retained = int64(384)
	if err := reservation.Reserve(retained); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	errs := make(chan error, len(destinations))
	var wg sync.WaitGroup
	for _, destination := range destinations {
		destination := destination
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- reservation.Transfer(destination)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Transfer failed: %v", err)
		}
	}

	if got := origin.BytesConsumed(); got != 0 {
		t.Fatalf("origin context retained %d bytes after transfers, want 0", got)
	}
	var owners int
	for i, destination := range destinations {
		got := destination.BytesConsumed()
		if got == retained {
			owners++
		} else if got != 0 {
			t.Fatalf("destination %d retained %d bytes, want 0 or %d", i, got, retained)
		}
	}
	if owners != 1 {
		t.Fatalf("number of destination owners = %d, want exactly 1", owners)
	}
	if got := reservation.Bytes(); got != retained {
		t.Fatalf("reservation owns %d bytes after transfers, want %d", got, retained)
	}
	reservation.Release()
	for i, destination := range destinations {
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("destination %d retained %d bytes after Release, want 0", i, got)
		}
	}
}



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


func TestRetainedByteReservationTransferAndReservePreservesTokenAtomically(t *testing.T) {
	t.Run("success preserves token identity", func(t *testing.T) {
		origin := NewEvaluationContextWithLimits(nil, 100, 256)
		destination := NewEvaluationContextWithLimits(nil, 100, 128)
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(64); err != nil {
			t.Fatal(err)
		}
		if err := reservation.TransferAndReserve(destination, 32); err != nil {
			t.Fatalf("TransferAndReserve: %v", err)
		}
		if reservation.Context() != destination {
			t.Fatal("reservation token did not retain its identity while changing owner")
		}
		if got := reservation.Bytes(); got != 96 {
			t.Fatalf("reservation bytes = %d, want 96", got)
		}
		if got := origin.BytesConsumed(); got != 0 {
			t.Fatalf("origin retained %d bytes after handoff, want 0", got)
		}
		if got := destination.BytesConsumed(); got != 96 {
			t.Fatalf("destination charged %d bytes, want 96", got)
		}
		if err := reservation.Release(); err != nil {
			t.Fatal(err)
		}
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("destination retained %d bytes after release, want 0", got)
		}
	})

	t.Run("failed admission preserves original owner and balance", func(t *testing.T) {
		origin := NewEvaluationContextWithLimits(nil, 100, 256)
		destination := NewEvaluationContextWithLimits(nil, 100, 95)
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(64); err != nil {
			t.Fatal(err)
		}
		if err := reservation.TransferAndReserve(destination, 32); err == nil {
			t.Fatal("TransferAndReserve unexpectedly exceeded destination byte limit")
		}
		if reservation.Context() != origin {
			t.Fatal("failed handoff changed the original token owner")
		}
		if got := reservation.Bytes(); got != 64 {
			t.Fatalf("failed handoff changed token balance to %d, want 64", got)
		}
		if got := origin.BytesConsumed(); got != 64 {
			t.Fatalf("failed handoff changed origin balance to %d, want 64", got)
		}
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("failed handoff charged destination %d bytes, want 0", got)
		}
		if err := reservation.TransferAndReserve(destination, 16); err != nil {
			t.Fatalf("retry with smaller incremental charge: %v", err)
		}
		if reservation.Context() != destination || reservation.Bytes() != 80 {
			t.Fatalf("successful retry owner=%p bytes=%d, want destination=%p bytes=80",
				reservation.Context(), reservation.Bytes(), destination)
		}
	})
}


func TestRetainedByteReservationTransferAndReserveRollsBackOnSourceRefundFailure(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 100, 256)
	destination := NewEvaluationContextWithLimits(nil, 100, 256)
	reservation := newRetainedByteReservation(source)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}

	// Simulate a stale refund: the token still owns 64 bytes, but its source
	// aggregate balance can no longer honor that refund.
	if !source.releaseBytes(64) {
		t.Fatal("test setup source refund failed")
	}
	if err := reservation.TransferAndReserve(destination, 32); err == nil {
		t.Fatal("TransferAndReserve unexpectedly succeeded with an underfunded source")
	}
	if reservation.Context() != source || reservation.Bytes() != 64 {
		t.Fatalf("failed transfer changed token owner=%p bytes=%d, want source=%p bytes=64",
			reservation.Context(), reservation.Bytes(), source)
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source balance after rejected handoff = %d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination balance after successful rollback = %d, want 0", got)
	}

	// Repair the source aggregate balance and retry the same token. The
	// rejected attempt must not have consumed or replaced any token ownership.
	if err := source.consumeBytes(64); err != nil {
		t.Fatalf("restore source aggregate balance: %v", err)
	}
	if err := reservation.TransferAndReserve(destination, 32); err != nil {
		t.Fatalf("TransferAndReserve after source repair: %v", err)
	}
	if reservation.Context() != destination || reservation.Bytes() != 96 {
		t.Fatalf("successful retry owner=%p bytes=%d, want destination=%p bytes=96",
			reservation.Context(), reservation.Bytes(), destination)
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 96 {
		t.Fatalf("balances after retry: source=%d destination=%d, want 0/96",
			source.BytesConsumed(), destination.BytesConsumed())
	}
	if err := reservation.Release(); err != nil {
		t.Fatal(err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retained %d bytes after release, want 0", destination.BytesConsumed())
	}
}


func TestRetainedReservationTransferRollbackErrorRetainsDestinationCharge(t *testing.T) {
	destination := NewEvaluationContextWithLimits(nil, 100, 256)
	if err := destination.consumeBytes(96); err != nil {
		t.Fatal(err)
	}
	// Simulate interference that makes the immediate rollback fail after
	// destination admission has already been recorded.
	if !destination.releaseBytes(96) {
		t.Fatal("test setup destination refund failed")
	}

	cause := errors.New("source reservation refund failed")
	err := retainRetainedReservationRollback(destination, 96, cause)
	if !errors.Is(err, cause) {
		t.Fatalf("rollback error %v does not preserve source refund cause", err)
	}
	var retryable RetryableTableCleanupError
	if !errors.As(err, &retryable) {
		t.Fatalf("rollback error %T does not expose RetryCleanup", err)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination balance before cleanup retry = %d, want 0", got)
	}
	if retryErr := retryable.RetryCleanup(); retryErr == nil {
		t.Fatal("RetryCleanup unexpectedly succeeded while destination balance was underfunded")
	}

	// Restore the aggregate charge represented by the retained cleanup token.
	if err := destination.consumeBytes(96); err != nil {
		t.Fatalf("restore destination aggregate charge: %v", err)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("RetryCleanup after restoring destination charge: %v", retryErr)
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination balance after cleanup retry = %d, want 0", got)
	}
	if retryErr := retryable.RetryCleanup(); retryErr != nil {
		t.Fatalf("repeated RetryCleanup: %v", retryErr)
	}
}


func TestTransferRetainedReservationsAcrossContextsIsAtomic(t *testing.T) {
	firstOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	secondOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 95)
	first := newRetainedByteReservation(firstOwner)
	second := newRetainedByteReservation(secondOwner)
	if err := first.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if err := second.Reserve(32); err != nil {
		t.Fatal(err)
	}

	iterator := &filterProjectDistinctTableIterator{
		distinct: distinctTableIterator{resourceReservation: first},
		callbackArgumentReservations: []*retainedByteReservation{second},
	}
	if err := transferTableIteratorRetainedReservations(iterator, tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("iterator transfer to undersized destination error=%v, want ErrEvaluationByteLimit", err)
	}
	if first.Context() != firstOwner || second.Context() != secondOwner {
		t.Fatal("failed multi-owner transfer changed a reservation owner")
	}
	if firstOwner.BytesConsumed() != 64 || secondOwner.BytesConsumed() != 32 || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("balances after failed transfer: first=%d second=%d destination=%d, want 64/32/0",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), tooSmall.BytesConsumed())
	}

	destination := NewEvaluationContextWithLimits(nil, 100, 128)
	if err := transferTableIteratorRetainedReservations(iterator, destination); err != nil {
		t.Fatalf("retry iterator multi-owner transfer: %v", err)
	}
	if first.Context() != destination || second.Context() != destination {
		t.Fatal("successful multi-owner transfer did not update every token owner")
	}
	if firstOwner.BytesConsumed() != 0 || secondOwner.BytesConsumed() != 0 || destination.BytesConsumed() != 96 {
		t.Fatalf("balances after successful transfer: first=%d second=%d destination=%d, want 0/0/96",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), destination.BytesConsumed())
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retained %d bytes after releases, want 0", destination.BytesConsumed())
	}
}


func TestTransferRetainedReservationsPreservesMixedOwnersAndIsIdempotent(t *testing.T) {
	originA := NewEvaluationContextWithLimits(nil, 100, 256)
	originB := NewEvaluationContextWithLimits(nil, 100, 256)
	destination := NewEvaluationContextWithLimits(nil, 100, 256)

	alreadyOwned := newRetainedByteReservation(destination)
	fromA := newRetainedByteReservation(originA)
	fromB := newRetainedByteReservation(originB)
	emptyFromA := newRetainedByteReservation(originA)
	for _, reservation := range []*retainedByteReservation{alreadyOwned, fromA, fromB} {
		if err := reservation.Reserve(32); err != nil {
			t.Fatalf("reserve mixed-owner token: %v", err)
		}
	}
	reservations := []*retainedByteReservation{
		alreadyOwned,
		fromA,
		fromB,
		emptyFromA,
		fromA, // A repeated token must be transferred and charged only once.
	}

	if err := transferRetainedReservations(reservations, destination); err != nil {
		t.Fatalf("first mixed-owner transfer: %v", err)
	}
	if alreadyOwned.Context() != destination || fromA.Context() != destination ||
		fromB.Context() != destination || emptyFromA.Context() != destination {
		t.Fatal("successful mixed-owner transfer did not converge every live token on destination")
	}
	if got := originA.BytesConsumed(); got != 0 {
		t.Fatalf("origin A retained %d bytes after transfer, want 0", got)
	}
	if got := originB.BytesConsumed(); got != 0 {
		t.Fatalf("origin B retained %d bytes after transfer, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 96 {
		t.Fatalf("destination balance after transfer = %d, want 96 (three 32-byte tokens)", got)
	}

	// Repeating the same handoff must not charge the already-converged tokens
	// again, including a duplicate pointer in the input slice.
	if err := transferRetainedReservations(reservations, destination); err != nil {
		t.Fatalf("idempotent mixed-owner transfer: %v", err)
	}
	if got := destination.BytesConsumed(); got != 96 {
		t.Fatalf("destination balance after repeated transfer = %d, want 96", got)
	}

	for _, reservation := range []*retainedByteReservation{alreadyOwned, fromA, fromB, emptyFromA} {
		if err := reservation.Release(); err != nil {
			t.Fatalf("release transferred token: %v", err)
		}
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination balance after releasing all transferred tokens = %d, want 0", got)
	}
	if originA.BytesConsumed() != 0 || originB.BytesConsumed() != 0 {
		t.Fatalf("origin balances after cleanup: A=%d B=%d, want 0/0",
			originA.BytesConsumed(), originB.BytesConsumed())
	}
}


func TestCallbackReservationTransferAcrossOwnersIsAtomic(t *testing.T) {
	firstOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	secondOwner := NewEvaluationContextWithLimits(nil, 100, 256)
	tooSmall := NewEvaluationContextWithLimits(nil, 100, 95)
	first := newRetainedByteReservation(firstOwner)
	second := newRetainedByteReservation(secondOwner)
	if err := first.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if err := second.Reserve(32); err != nil {
		t.Fatal(err)
	}
	reservations := []*retainedByteReservation{first, second, first}

	if err := transferTableIteratorCallbackReservations(reservations, tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("callback transfer to undersized destination error=%v, want ErrEvaluationByteLimit", err)
	}
	if first.Context() != firstOwner || second.Context() != secondOwner {
		t.Fatal("failed callback transfer changed a reservation owner")
	}
	if firstOwner.BytesConsumed() != 64 || secondOwner.BytesConsumed() != 32 || tooSmall.BytesConsumed() != 0 {
		t.Fatalf("balances after failed callback transfer: first=%d second=%d destination=%d, want 64/32/0",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), tooSmall.BytesConsumed())
	}

	destination := NewEvaluationContextWithLimits(nil, 100, 128)
	if err := transferTableIteratorCallbackReservations(reservations, destination); err != nil {
		t.Fatalf("retry callback transfer: %v", err)
	}
	if first.Context() != destination || second.Context() != destination {
		t.Fatal("successful callback transfer did not update every unique token owner")
	}
	if firstOwner.BytesConsumed() != 0 || secondOwner.BytesConsumed() != 0 || destination.BytesConsumed() != 96 {
		t.Fatalf("balances after successful callback transfer: first=%d second=%d destination=%d, want 0/0/96",
			firstOwner.BytesConsumed(), secondOwner.BytesConsumed(), destination.BytesConsumed())
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination retained %d bytes after callback releases, want 0", destination.BytesConsumed())
	}
}
