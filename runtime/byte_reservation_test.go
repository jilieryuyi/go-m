package runtime

import (
	"errors"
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
