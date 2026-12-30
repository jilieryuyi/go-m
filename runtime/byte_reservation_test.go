package runtime

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

func TestRetainedByteReservationTransfersAndReleases(t *testing.T) {
	first := NewEvaluationContextWithLimits(nil, 10, 512)
	second := NewEvaluationContextWithLimits(nil, 10, 512)
	reservation := newRetainedByteReservation(first)
	if err := reservation.Reserve(128); err != nil { t.Fatal(err) }
	if err := reservation.Transfer(second); err != nil { t.Fatal(err) }
	if err := first.consumeBytes(512); err != nil { t.Fatalf("old context still charged: %v", err) }
	if err := second.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("new context did not receive transferred charge: %v", err)
	}
	tooSmall := NewEvaluationContextWithLimits(nil, 10, 32)
	if err := reservation.Transfer(tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized transfer error = %v, want byte limit", err)
	}
	if reservation.Context() != second || reservation.Bytes() != 128 {
		t.Fatal("failed transfer changed reservation ownership")
	}
	if err := second.consumeBytes(384); err != nil { t.Fatalf("failed transfer changed old charge: %v", err) }
	final := NewEvaluationContextWithLimits(nil, 10, 512)
	if err := reservation.Transfer(final); err != nil { t.Fatal(err) }
	if err := final.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("final context missing reservation: %v", err)
	}
	reservation.Release()
	if err := final.consumeBytes(512); err != nil { t.Fatalf("Release did not refund bytes: %v", err) }
	reservation.Release()
	if got := final.BytesConsumed(); got != 512 {
		t.Fatalf("second Release changed accounting: consumed = %d, want 512", got)
	}
	if err := final.consumeBytes(1); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("second Release freed bytes: %v", err)
	}
}

func TestRetainedByteReservationGrowthFailureKeepsExistingCharge(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 160)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(128); err != nil { t.Fatal(err) }
	if err := reservation.Reserve(64); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("growth error = %v, want byte limit", err)
	}
	if reservation.Bytes() != 128 || reservation.Context() != ctx {
		t.Fatalf("reservation after failed growth = %d bytes in %p", reservation.Bytes(), reservation.Context())
	}
	reservation.Release()
	if err := ctx.consumeBytes(160); err != nil { t.Fatalf("Release did not return existing charge: %v", err) }
}

func TestRetainedByteReservationRejectsInvalidGrowth(t *testing.T) {
	ctx := NewEvaluationContext()
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(-1); err == nil { t.Fatal("negative reservation unexpectedly succeeded") }
	if reservation.Bytes() != 0 || reservation.Context() != ctx {
		t.Fatal("invalid reservation mutated state")
	}
}


func TestRetainedByteReservationTransferAndReleaseAreLinearizable(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		first := NewEvaluationContextWithLimits(nil, 10, 256)
		second := NewEvaluationContextWithLimits(nil, 10, 256)
		reservation := newRetainedByteReservation(first)
		if err := reservation.Reserve(64); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var transferErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			transferErr = reservation.Transfer(second)
		}()
		go func() {
			defer wg.Done()
			<-start
			reservation.Release()
		}()
		close(start)
		wg.Wait()

		if transferErr != nil && reservation.Bytes() != 0 {
			t.Fatalf("round %d failed Transfer left %d owned bytes", round, reservation.Bytes())
		}
		if got := first.BytesConsumed(); got != 0 {
			t.Fatalf("round %d old context retained %d bytes", round, got)
		}
		if got := second.BytesConsumed(); got != 0 {
			t.Fatalf("round %d destination context retained %d bytes", round, got)
		}
		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d reservation retained %d bytes after Release", round, got)
		}
		if reservation.Context() != nil {
			t.Fatalf("round %d released reservation retained a context", round)
		}
	}
}

func TestRetainedByteReservationReserveAndTransferShareOneOwner(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		first := NewEvaluationContextWithLimits(nil, 10, 256)
		second := NewEvaluationContextWithLimits(nil, 10, 256)
		reservation := newRetainedByteReservation(first)
		if err := reservation.Reserve(64); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var reserveErr, transferErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			reserveErr = reservation.Reserve(32)
		}()
		go func() {
			defer wg.Done()
			<-start
			transferErr = reservation.Transfer(second)
		}()
		close(start)
		wg.Wait()

		if reserveErr != nil || transferErr != nil {
			t.Fatalf("round %d concurrent operations: Reserve=%v Transfer=%v", round, reserveErr, transferErr)
		}
		if reservation.Context() != second {
			t.Fatalf("round %d owner context = %p, want destination %p", round, reservation.Context(), second)
		}
		if got := reservation.Bytes(); got != 96 {
			t.Fatalf("round %d owned bytes = %d, want 96", round, got)
		}
		if got := first.BytesConsumed(); got != 0 {
			t.Fatalf("round %d old context retained %d bytes", round, got)
		}
		if got := second.BytesConsumed(); got != 96 {
			t.Fatalf("round %d destination context charged %d bytes, want 96", round, got)
		}

		reservation.Release()
		if got := first.BytesConsumed(); got != 0 {
			t.Fatalf("round %d old context after Release = %d, want 0", round, got)
		}
		if got := second.BytesConsumed(); got != 0 {
			t.Fatalf("round %d destination context after Release = %d, want 0", round, got)
		}
	}
}


func TestRetainedByteReservationConcurrentTransfersSingleOwnerRounds(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 10, 512)
		destinations := []*EvaluationContext{
			NewEvaluationContextWithLimits(nil, 10, 512),
			NewEvaluationContextWithLimits(nil, 10, 512),
			NewEvaluationContextWithLimits(nil, 10, 512),
		}
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(96); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make([]error, len(destinations))
		for i, destination := range destinations {
			wg.Add(1)
			go func(i int, destination *EvaluationContext) {
				defer wg.Done()
				<-start
				errs[i] = reservation.Transfer(destination)
			}(i, destination)
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d Transfer to destination %d: %v", round, i, err)
			}
		}

		owner := reservation.Context()
		if owner == nil {
			t.Fatalf("round %d concurrent transfers lost reservation owner", round)
		}
		if got := reservation.Bytes(); got != 96 {
			t.Fatalf("round %d reservation balance = %d, want 96", round, got)
		}
		if got := origin.BytesConsumed(); got != 0 {
			t.Fatalf("round %d origin retained %d bytes", round, got)
		}
		chargedDestinations := 0
		for i, destination := range destinations {
			got := destination.BytesConsumed()
			if destination == owner {
				chargedDestinations++
				if got != 96 {
					t.Fatalf("round %d final owner %d charged %d bytes, want 96", round, i, got)
				}
			} else if got != 0 {
				t.Fatalf("round %d non-owner destination %d retained %d bytes", round, i, got)
			}
		}
		if chargedDestinations != 1 {
			t.Fatalf("round %d charged destination count = %d, want exactly 1", round, chargedDestinations)
		}
		reservation.Release()
		for i, destination := range destinations {
			if got := destination.BytesConsumed(); got != 0 {
				t.Fatalf("round %d destination %d after Release = %d, want 0", round, i, got)
			}
		}
	}
}

func TestRetainedByteReservationConcurrentPartialRefundAndTransfer(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 10, 512)
		destination := NewEvaluationContextWithLimits(nil, 10, 512)
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(128); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var refundErr, transferErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			refundErr = reservation.ReleaseBytes(32)
		}()
		go func() {
			defer wg.Done()
			<-start
			transferErr = reservation.Transfer(destination)
		}()
		close(start)
		wg.Wait()
		if refundErr != nil || transferErr != nil {
			t.Fatalf("round %d concurrent operations: refund=%v transfer=%v", round, refundErr, transferErr)
		}
		if reservation.Context() != destination {
			t.Fatalf("round %d owner context is not destination", round)
		}
		if got := reservation.Bytes(); got != 96 {
			t.Fatalf("round %d reservation balance = %d, want 96", round, got)
		}
		if got := origin.BytesConsumed(); got != 0 {
			t.Fatalf("round %d origin retained %d bytes", round, got)
		}
		if got := destination.BytesConsumed(); got != 96 {
			t.Fatalf("round %d destination charged %d bytes, want 96", round, got)
		}
		reservation.Release()
		if got := destination.BytesConsumed(); got != 0 {
			t.Fatalf("round %d destination after Release = %d, want 0", round, got)
		}
	}
}


func TestRetainedByteReservationPreservesOwnershipWhenRefundFails(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 128)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}

	// Simulate an unrelated/stale refund that makes the aggregate balance
	// smaller than this token's independently tracked ownership.
	if !ctx.releaseBytes(64) {
		t.Fatal("test setup refund failed")
	}
	if err := reservation.ReleaseBytes(16); err == nil {
		t.Fatal("partial refund unexpectedly succeeded with insufficient aggregate balance")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("token balance after failed partial refund = %d, want 64", got)
	}

	if err := reservation.Release(); err == nil {
		t.Fatal("full release unexpectedly succeeded with insufficient aggregate balance")
	}
	if got := reservation.Bytes(); got != 64 {
		t.Fatalf("token balance after failed full release = %d, want 64", got)
	}
	if reservation.Context() != ctx {
		t.Fatal("failed release discarded the original context")
	}

	// Restore the missing aggregate charge and retry; the intact token can
	// now release exactly the bytes it still owns.
	if err := ctx.consumeBytes(64); err != nil {
		t.Fatalf("restore aggregate charge: %v", err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("full release after restoring aggregate charge: %v", err)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("token balance after successful retry = %d, want 0", got)
	}
	if reservation.Context() != nil {
		t.Fatal("released token retained its context")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context usage after successful retry = %d, want 0", got)
	}
}

func TestRetainedByteReservationTransferRollsBackDestinationWhenSourceRefundFails(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 10, 128)
	destination := NewEvaluationContextWithLimits(nil, 10, 128)
	reservation := newRetainedByteReservation(source)
	if err := reservation.Reserve(64); err != nil {
		t.Fatal(err)
	}
	if !source.releaseBytes(64) {
		t.Fatal("test setup refund failed")
	}

	if err := reservation.Transfer(destination); err == nil {
		t.Fatal("Transfer unexpectedly succeeded with inconsistent source balance")
	}
	if reservation.Context() != source || reservation.Bytes() != 64 {
		t.Fatal("failed Transfer changed original reservation ownership")
	}
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination retained %d bytes after failed Transfer, want 0", got)
	}

	if err := source.consumeBytes(64); err != nil {
		t.Fatalf("restore source aggregate charge: %v", err)
	}
	if err := reservation.Transfer(destination); err != nil {
		t.Fatalf("Transfer after restoring source charge: %v", err)
	}
	if got := source.BytesConsumed(); got != 0 {
		t.Fatalf("source usage after successful Transfer = %d, want 0", got)
	}
	if got := destination.BytesConsumed(); got != 64 {
		t.Fatalf("destination usage after successful Transfer = %d, want 64", got)
	}
	reservation.Release()
	if got := destination.BytesConsumed(); got != 0 {
		t.Fatalf("destination usage after Release = %d, want 0", got)
	}
}


func TestRetainedByteReservationOppositeTransfersAreDeadlockFreeAndConserved(t *testing.T) {
	const rounds = 128
	for round := 0; round < rounds; round++ {
		left := NewEvaluationContextWithLimits(nil, 10, 128)
		right := NewEvaluationContextWithLimits(nil, 10, 128)
		leftOwner := newRetainedByteReservation(left)
		rightOwner := newRetainedByteReservation(right)
		if err := leftOwner.Reserve(64); err != nil {
			t.Fatalf("round %d left Reserve: %v", round, err)
		}
		if err := rightOwner.Reserve(64); err != nil {
			t.Fatalf("round %d right Reserve: %v", round, err)
		}

		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			errs <- leftOwner.Transfer(right)
		}()
		go func() {
			defer wg.Done()
			<-start
			errs <- rightOwner.Transfer(left)
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d opposite Transfer: %v", round, err)
			}
		}

		// Both transfers move one 64-byte token, so the totals are conserved
		// while the per-context split depends on which transfer ran first.
		total := left.BytesConsumed() + right.BytesConsumed()
		if total != 128 {
			t.Fatalf("round %d transferred usage total = %d, want 128", round, total)
		}
		if got := left.BytesConsumed(); got > 128 {
			t.Fatalf("round %d left usage = %d, want at most 128", round, got)
		}
		if got := right.BytesConsumed(); got > 128 {
			t.Fatalf("round %d right usage = %d, want at most 128", round, got)
		}
		if err := leftOwner.Release(); err != nil {
			t.Fatalf("round %d release left owner: %v", round, err)
		}
		if err := rightOwner.Release(); err != nil {
			t.Fatalf("round %d release right owner: %v", round, err)
		}
		if got := left.BytesConsumed(); got != 0 {
			t.Fatalf("round %d left usage after release = %d, want 0", round, got)
		}
		if got := right.BytesConsumed(); got != 0 {
			t.Fatalf("round %d right usage after release = %d, want 0", round, got)
		}
	}
}


func TestReleaseReservationAndJoinPreservesTokenForRetry(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 64)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(24); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(24) {
		t.Fatal("failed to arrange an inconsistent aggregate balance")
	}

	originalErr := errors.New("conversion failed")
	resultErr := originalErr
	releaseReservationAndJoin(reservation, "conversion reservation cleanup", &resultErr)
	if !errors.Is(resultErr, originalErr) {
		t.Fatalf("joined error %v does not preserve original error", resultErr)
	}
	if !strings.Contains(resultErr.Error(), "conversion reservation cleanup") {
		t.Fatalf("joined error %v does not report cleanup failure", resultErr)
	}
	if reservation.Bytes() != 24 || reservation.Context() != ctx {
		t.Fatal("failed cleanup discarded reservation ownership")
	}

	if err := ctx.consumeBytes(24); err != nil {
		t.Fatalf("repair aggregate balance: %v", err)
	}
	resultErr = nil
	releaseReservationAndJoin(reservation, "conversion reservation retry", &resultErr)
	if resultErr != nil {
		t.Fatalf("cleanup retry returned error: %v", resultErr)
	}
	if reservation.Bytes() != 0 || reservation.Context() != nil {
		t.Fatal("successful cleanup retry did not release token")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("context usage after cleanup retry = %d, want 0", got)
	}
}


func TestReleaseReservationErrorJoinsCauseAndCleanupFailure(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 10, 64)
	reservation := newRetainedByteReservation(ctx)
	if err := reservation.Reserve(16); err != nil {
		t.Fatal(err)
	}
	if !ctx.releaseBytes(16) {
		t.Fatal("failed to arrange an inconsistent aggregate balance")
	}
	cause := errors.New("row conversion failed")
	got := releaseReservationError(reservation, "row scratch release", cause)
	if !errors.Is(got, cause) {
		t.Fatalf("returned error %v does not preserve operation cause", got)
	}
	if !strings.Contains(got.Error(), "row scratch release") {
		t.Fatalf("returned error %v does not expose cleanup failure", got)
	}
	if reservation.Bytes() != 16 || reservation.Context() != ctx {
		t.Fatal("failed scratch cleanup discarded reservation ownership")
	}
}


// P10-1973: independently owned tokens may make several successful hops,
// encounter a rejected destination, and then recover without a cross-token
// transaction. Every step must conserve each token's charge.
func TestRetainedByteReservationsMultiHopPartialTransferRecovery(t *testing.T) {
	contexts := []*EvaluationContext{
		NewEvaluationContextWithLimits(nil, 10, 512),
		NewEvaluationContextWithLimits(nil, 10, 512),
		NewEvaluationContextWithLimits(nil, 10, 512),
		NewEvaluationContextWithLimits(nil, 10, 512),
		NewEvaluationContextWithLimits(nil, 10, 512),
	}
	first := newRetainedByteReservation(contexts[0])
	second := newRetainedByteReservation(contexts[0])
	if err := first.Reserve(96); err != nil { t.Fatal(err) }
	if err := second.Reserve(64); err != nil { t.Fatal(err) }

	// Move both tokens through two common owners. Aggregate charges must be
	// the sum of token balances, never a duplicated source/destination charge.
	for _, destination := range []*EvaluationContext{contexts[1], contexts[2]} {
		if err := first.Transfer(destination); err != nil { t.Fatalf("first transfer: %v", err) }
		if err := second.Transfer(destination); err != nil { t.Fatalf("second transfer: %v", err) }
		for i, ctx := range contexts {
			want := int64(0)
			if ctx == destination { want = 160 }
			if got := ctx.BytesConsumed(); got != want {
				t.Fatalf("context %d usage=%d after common handoff, want %d", i, got, want)
			}
		}
	}

	// Split the owners, then make the second token's destination too small.
	if err := first.Transfer(contexts[3]); err != nil { t.Fatal(err) }
	if err := second.Transfer(contexts[4]); err != nil { t.Fatal(err) }
	if err := second.Transfer(NewEvaluationContextWithLimits(nil, 10, 63)); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized second-token transfer=%v, want ErrEvaluationByteLimit", err)
	}
	if first.Context() != contexts[3] || first.Bytes() != 96 {
		t.Fatal("first token ownership changed after unrelated rejected transfer")
	}
	if second.Context() != contexts[4] || second.Bytes() != 64 {
		t.Fatal("second token ownership changed after rejected transfer")
	}
	if contexts[3].BytesConsumed() != 96 || contexts[4].BytesConsumed() != 64 {
		t.Fatalf("split balances=%d/%d, want 96/64", contexts[3].BytesConsumed(), contexts[4].BytesConsumed())
	}

	// Release one token, then retry the other through the now-available
	// destination. A failed handoff must not poison later valid transfers.
	if err := first.Release(); err != nil { t.Fatal(err) }
	if err := second.Transfer(contexts[3]); err != nil { t.Fatalf("recovered transfer: %v", err) }
	if contexts[3].BytesConsumed() != 64 || contexts[4].BytesConsumed() != 0 {
		t.Fatalf("balances after recovery=%d/%d, want 64/0", contexts[3].BytesConsumed(), contexts[4].BytesConsumed())
	}
	if err := second.Release(); err != nil { t.Fatal(err) }
	for i, ctx := range contexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retained %d bytes after final releases", i, got)
		}
	}
}


// P10-1974: exercise the full sequential state-transition path rather than
// isolated operation pairs. Failed transitions must be non-mutating, while
// successful partial refunds and handoffs preserve the exact remaining charge.
func TestRetainedByteReservationMixedLifecycleTransitionsConserveOwnership(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 10, 512)
	middle := NewEvaluationContextWithLimits(nil, 10, 512)
	final := NewEvaluationContextWithLimits(nil, 10, 512)
	tooSmall := NewEvaluationContextWithLimits(nil, 10, 49)
	reservation := newRetainedByteReservation(origin)

	assertState := func(stage string, owner *EvaluationContext, balance int64) {
		t.Helper()
		if reservation.Context() != owner || reservation.Bytes() != balance {
			t.Fatalf("%s: token owner/balance=(%p,%d), want (%p,%d)",
				stage, reservation.Context(), reservation.Bytes(), owner, balance)
		}
		for name, ctx := range map[string]*EvaluationContext{
			"origin": origin, "middle": middle, "final": final, "tooSmall": tooSmall,
		} {
			want := int64(0)
			if ctx == owner { want = balance }
			if got := ctx.BytesConsumed(); got != want {
				t.Fatalf("%s: %s usage=%d, want %d", stage, name, got, want)
			}
		}
	}

	if err := reservation.Reserve(100); err != nil { t.Fatal(err) }
	assertState("initial reserve", origin, 100)

	if err := reservation.ReleaseBytes(30); err != nil { t.Fatalf("first partial refund: %v", err) }
	assertState("partial refund", origin, 70)

	if err := reservation.ReleaseBytes(71); err == nil {
		t.Fatal("over-refund unexpectedly succeeded")
	}
	if err := reservation.ReleaseBytes(-1); err == nil {
		t.Fatal("negative partial refund unexpectedly succeeded")
	}
	assertState("rejected refunds", origin, 70)

	if err := reservation.Transfer(tooSmall); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized handoff=%v, want ErrEvaluationByteLimit", err)
	}
	assertState("rejected handoff", origin, 70)

	if err := reservation.Transfer(middle); err != nil { t.Fatalf("first handoff: %v", err) }
	assertState("first handoff", middle, 70)

	if err := reservation.Reserve(20); err != nil { t.Fatalf("growth after handoff: %v", err) }
	assertState("growth after handoff", middle, 90)

	if err := reservation.Transfer(final); err != nil { t.Fatalf("second handoff: %v", err) }
	assertState("second handoff", final, 90)

	if err := reservation.ReleaseBytes(40); err != nil { t.Fatalf("final partial refund: %v", err) }
	assertState("final partial refund", final, 50)

	if err := reservation.Release(); err != nil { t.Fatalf("final release: %v", err) }
	assertState("final release", nil, 0)

	// Terminal Release is idempotent and cannot be used to resurrect a token.
	if err := reservation.Reserve(1); err == nil {
		t.Fatal("Reserve unexpectedly resurrected a fully released token")
	}
	if err := reservation.Transfer(origin); err == nil {
		t.Fatal("Transfer unexpectedly resurrected a fully released token")
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("repeated Release: %v", err)
	}
	assertState("terminal state", nil, 0)
}

func TestTransferRetainedReservationsReportsEveryToken(t *testing.T) {
	source := NewEvaluationContextWithLimits(nil, 10, 256)
	destination := NewEvaluationContextWithLimits(nil, 10, 256)
	first := newRetainedByteReservation(source)
	second := newRetainedByteReservation(source)
	if err := first.Reserve(32); err != nil {
		t.Fatal(err)
	}
	if err := second.Reserve(64); err != nil {
		t.Fatal(err)
	}

	var events []retainedByteReservationReleaseObservation
	restore := setRetainedByteReservationReleaseObserver(func(event retainedByteReservationReleaseObservation) {
		events = append(events, event)
	})
	err := transferRetainedReservations([]*retainedByteReservation{first, second, first}, destination)
	restore()
	if err != nil {
		t.Fatalf("batch transfer: %v", err)
	}

	if len(events) != 4 {
		t.Fatalf("observer events = %d, want 4 (out/in for each unique token): %+v", len(events), events)
	}
	seen := make(map[*retainedByteReservation]map[string]retainedByteReservationReleaseObservation)
	for _, event := range events {
		if event.callsite != "transferRetainedReservations" {
			t.Errorf("event callsite = %q, want transferRetainedReservations", event.callsite)
		}
		if seen[event.reservation] == nil {
			seen[event.reservation] = make(map[string]retainedByteReservationReleaseObservation)
		}
		seen[event.reservation][event.operation] = event
	}
	for reservation, wantBytes := range map[*retainedByteReservation]int64{first: 32, second: 64} {
		byOperation := seen[reservation]
		if len(byOperation) != 2 {
			t.Fatalf("reservation %p operations = %v, want transfer-out and transfer-in", reservation, byOperation)
		}
		out := byOperation["batch-transfer-out"]
		if out.reservation != reservation || out.context != source || out.bytes != wantBytes || out.before != 96 || out.after != 0 {
			t.Errorf("out event = %+v, want source transfer of %d bytes (96 -> 0)", out, wantBytes)
		}
		in := byOperation["batch-transfer-in"]
		if in.reservation != reservation || in.context != destination || in.bytes != wantBytes || in.before != 0 || in.after != 96 {
			t.Errorf("in event = %+v, want destination transfer of %d bytes (0 -> 96)", in, wantBytes)
		}
	}
	if source.BytesConsumed() != 0 || destination.BytesConsumed() != 96 {
		t.Fatalf("balances after transfer: source=%d destination=%d, want 0/96", source.BytesConsumed(), destination.BytesConsumed())
	}
	first.Release()
	second.Release()
	if destination.BytesConsumed() != 0 {
		t.Fatalf("destination balance after release = %d, want 0", destination.BytesConsumed())
	}
}
