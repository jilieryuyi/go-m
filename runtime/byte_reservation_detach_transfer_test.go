package runtime

import (
	"sync"
	"testing"
)

// P10-824: Detach and Transfer compete for the same retained charge. Exactly
// one operation may determine where the charge is left: Transfer moves it to
// the destination before Detach makes it caller-owned, or Detach preserves it
// in the origin and makes a later Transfer fail.
func TestRetainedByteReservationDetachAndTransferAreLinearizable(t *testing.T) {
	const rounds = 256
	const charge int64 = 80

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
			reservation.Detach()
		}()
		close(start)
		wg.Wait()

		if reservation.Bytes() != 0 || reservation.Context() != nil {
			t.Fatalf("round %d detached token still owns %d bytes in %p",
				round, reservation.Bytes(), reservation.Context())
		}
		if transferErr == nil {
			if got := origin.BytesConsumed(); got != 0 {
				t.Fatalf("round %d origin retained %d bytes after successful Transfer+Detach", round, got)
			}
			if got := destination.BytesConsumed(); got != charge {
				t.Fatalf("round %d destination charge = %d, want detached %d", round, got, charge)
			}
		} else {
			if got := origin.BytesConsumed(); got != charge {
				t.Fatalf("round %d origin charge after Detach-first = %d, want %d", round, got, charge)
			}
			if got := destination.BytesConsumed(); got != 0 {
				t.Fatalf("round %d failed Transfer charged destination %d bytes", round, got)
			}
		}

		// Once detached, Release must not reclaim caller-owned bytes regardless
		// of which context won the Transfer/Detach race.
		reservation.Release()
		if transferErr == nil {
			if got := destination.BytesConsumed(); got != charge {
				t.Fatalf("round %d Release reclaimed detached destination charge: %d", round, got)
			}
		} else if got := origin.BytesConsumed(); got != charge {
			t.Fatalf("round %d Release reclaimed detached origin charge: %d", round, got)
		}
	}
}
