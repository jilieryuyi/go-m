package runtime

import (
	"sync"
	"testing"
)

// P10-1053: Transfer and Release must linearize on the reservation token.
// Regardless of which operation wins, no context may retain the token's charge.
func TestRetainedByteReservationConcurrentTransferAndRelease(t *testing.T) {
	const rounds = 128
	const owned = int64(96)
	for round := 0; round < rounds; round++ {
		origin := NewEvaluationContextWithLimits(nil, 100, 512)
		destination := NewEvaluationContextWithLimits(nil, 100, 512)
		if err := origin.consumeBytes(13); err != nil {
			t.Fatal(err)
		}
		if err := destination.consumeBytes(17); err != nil {
			t.Fatal(err)
		}
		reservation := newRetainedByteReservation(origin)
		if err := reservation.Reserve(owned); err != nil {
			t.Fatalf("round %d initial Reserve: %v", round, err)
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
			t.Fatalf("round %d token balance after Transfer/Release race = %d, want 0", round, got)
		}
		if got := reservation.Context(); got != nil {
			t.Fatalf("round %d token context after Release = %p, want nil (transfer error: %v)", round, got, transferErr)
		}
		if got, want := origin.BytesConsumed(), int64(13); got != want {
			t.Fatalf("round %d origin bytes = %d, want unrelated %d", round, got, want)
		}
		if got, want := destination.BytesConsumed(), int64(17); got != want {
			t.Fatalf("round %d destination bytes = %d, want unrelated %d", round, got, want)
		}
		if transferErr == nil {
			// A successful Transfer may have linearized before Release. Its
			// destination charge must nevertheless have been refunded by Release.
			if got := destination.BytesConsumed(); got != 17 {
				t.Fatalf("round %d transferred charge survived Release: %d", round, got)
			}
		}
	}
}
