package runtime

import (
	"errors"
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
	if err := final.consumeBytes(512); err != nil { t.Fatalf("second Release changed accounting: %v", err) }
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
