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


// P10-1963: simultaneous handoffs from one retained token must serialize as
// a chain of ownership moves. The final token owner is the only context that
// may carry the retained balance, regardless of goroutine scheduling.
func TestRetainedByteReservationConcurrentMultiContextHandoffs(t *testing.T) {
	const destinations = 32
	const owned = int64(192)
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	contexts := make([]*EvaluationContext, destinations)
	for i := range contexts {
		contexts[i] = NewEvaluationContextWithLimits(nil, 100, 1024)
	}
	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(owned); err != nil {
		t.Fatalf("initial Reserve: %v", err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, destinations)
	for i := range contexts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = reservation.Transfer(contexts[i])
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Transfer to context %d: %v", i, err)
		}
	}

	owner := reservation.Context()
	if owner == nil {
		t.Fatal("reservation lost its owner after successful concurrent handoffs")
	}
	charged := 0
	for i, ctx := range contexts {
		got := ctx.BytesConsumed()
		if ctx == owner {
			charged++
			if got != owned {
				t.Fatalf("final owner context %d has %d bytes, want %d", i, got, owned)
			}
			continue
		}
		if got != 0 {
			t.Fatalf("non-owner context %d retains %d bytes after handoffs", i, got)
		}
	}
	if charged != 1 {
		t.Fatalf("number of charged owners=%d, want exactly one", charged)
	}
	if origin.BytesConsumed() != 0 || reservation.Bytes() != owned {
		t.Fatalf("origin=%d reservation=%d, want 0/%d", origin.BytesConsumed(), reservation.Bytes(), owned)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("Release final owner: %v", err)
	}
	for i, ctx := range contexts {
		if got := ctx.BytesConsumed(); got != 0 {
			t.Fatalf("context %d retains %d bytes after Release", i, got)
		}
	}
	if reservation.Context() != nil || reservation.Bytes() != 0 {
		t.Fatal("released token retained context or bytes")
	}
}
