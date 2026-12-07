package runtime

import (
    "errors"
    "testing"
)

func TestEvaluationByteReservationTransfersAndReleases(t *testing.T) {
    reservation := evaluationByteReservation{}
    first := NewEvaluationContextWithLimits(nil, 10, 512)
    second := NewEvaluationContextWithLimits(nil, 10, 512)
    if err := reservation.Reserve(first, 128); err != nil { t.Fatal(err) }
    if err := reservation.Reserve(second, 0); err != nil { t.Fatal(err) }
    if err := first.consumeBytes(512); err != nil { t.Fatalf("old context still charged: %v", err) }
    if err := second.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) {
        t.Fatalf("new context did not receive transferred charge: %v", err)
    }
    tooSmall := NewEvaluationContextWithLimits(nil, 10, 32)
    if err := reservation.Reserve(tooSmall, 0); !errors.Is(err, ErrEvaluationByteLimit) {
        t.Fatalf("undersized transfer error = %v, want byte limit", err)
    }
    if err := second.consumeBytes(512); err != nil { t.Fatalf("failed transfer left old charge: %v", err) }
    final := NewEvaluationContextWithLimits(nil, 10, 512)
    if err := reservation.Reserve(final, 0); err != nil { t.Fatal(err) }
    if err := final.consumeBytes(385); !errors.Is(err, ErrEvaluationByteLimit) {
        t.Fatalf("final context missing reservation: %v", err)
    }
    reservation.Release()
    if err := final.consumeBytes(512); err != nil { t.Fatalf("Release did not refund bytes: %v", err) }
    reservation.Release()
    if err := final.consumeBytes(512); err != nil { t.Fatalf("second Release changed accounting: %v", err) }
}

func TestEvaluationByteReservationRejectsInvalidGrowth(t *testing.T) {
    reservation := evaluationByteReservation{}
    if err := reservation.Reserve(NewEvaluationContext(), -1); err == nil {
        t.Fatal("negative reservation unexpectedly succeeded")
    }
    if reservation.bytes != 0 || reservation.context != nil {
        t.Fatalf("invalid reservation mutated state: %+v", reservation)
    }
}
