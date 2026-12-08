package runtime

import (
	"sync"
	"testing"
)

func TestRetainedByteReservationDetachTransfersLifetimeOwnership(t *testing.T) {
	origin := NewEvaluationContextWithLimits(nil, 100, 1024)
	destination := NewEvaluationContextWithLimits(nil, 100, 1024)
	const unrelated int64 = 19
	if err := origin.consumeBytes(unrelated); err != nil {
		t.Fatal(err)
	}

	reservation := newRetainedByteReservation(origin)
	if err := reservation.Reserve(128); err != nil {
		t.Fatal(err)
	}
	if err := reservation.ReleaseBytes(32); err != nil {
		t.Fatal(err)
	}
	if err := reservation.Transfer(destination); err != nil {
		t.Fatal(err)
	}
	if got, want := destination.BytesConsumed(), int64(96); got != want {
		t.Fatalf("destination before Detach = %d, want %d", got, want)
	}

	// Detach ends token ownership but deliberately leaves the charge with the
	// published value's longer-lived evaluation context.
	reservation.Detach()
	if got := reservation.Context(); got != nil {
		t.Fatalf("context after Detach = %p, want nil", got)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("token balance after Detach = %d, want 0", got)
	}
	if got := origin.BytesConsumed(); got != unrelated {
		t.Fatalf("origin bytes after Detach = %d, want unrelated %d", got, unrelated)
	}
	if got := destination.BytesConsumed(); got != 96 {
		t.Fatalf("destination bytes after Detach = %d, want detached charge 96", got)
	}

	if err := reservation.Reserve(1); err == nil {
		t.Fatal("detached token accepted Reserve")
	}
	if err := reservation.ReleaseBytes(1); err == nil {
		t.Fatal("detached token accepted ReleaseBytes")
	}
	if err := reservation.Transfer(origin); err == nil {
		t.Fatal("detached token accepted Transfer")
	}
	reservation.Detach()
	reservation.Release()
	if got := destination.BytesConsumed(); got != 96 {
		t.Fatalf("later token cleanup refunded detached charge: got %d, want 96", got)
	}
	if got := origin.BytesConsumed(); got != unrelated {
		t.Fatalf("later token cleanup changed origin unrelated bytes: got %d, want %d", got, unrelated)
	}
}

func TestRetainedByteReservationDetachClosesEmptyToken(t *testing.T) {
	ctx := NewEvaluationContextWithLimits(nil, 100, 256)
	reservation := newRetainedByteReservation(ctx)
	reservation.Detach()

	if got := reservation.Context(); got != nil {
		t.Fatalf("empty detached token context = %p, want nil", got)
	}
	if got := reservation.Bytes(); got != 0 {
		t.Fatalf("empty detached token bytes = %d, want 0", got)
	}
	if err := reservation.Reserve(0); err == nil {
		t.Fatal("empty detached token accepted zero-byte Reserve")
	}
	if err := reservation.ReleaseBytes(0); err == nil {
		t.Fatal("empty detached token accepted zero-byte ReleaseBytes")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("empty Detach charged %d bytes, want 0", got)
	}
}

func TestRetainedByteReservationConcurrentDetachAndRelease(t *testing.T) {
	const rounds = 256
	const charge int64 = 64

	for round := 0; round < rounds; round++ {
		ctx := NewEvaluationContextWithLimits(nil, 100, 256)
		reservation := newRetainedByteReservation(ctx)
		if err := reservation.Reserve(charge); err != nil {
			t.Fatalf("round %d Reserve: %v", round, err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			reservation.Detach()
		}()
		go func() {
			defer wg.Done()
			<-start
			reservation.Release()
		}()
		close(start)
		wg.Wait()

		if got := reservation.Bytes(); got != 0 {
			t.Fatalf("round %d token bytes after Detach/Release = %d, want 0", round, got)
		}
		if got := reservation.Context(); got != nil {
			t.Fatalf("round %d token context after Detach/Release = %p, want nil", round, got)
		}
		if got := ctx.BytesConsumed(); got != 0 && got != charge {
			t.Fatalf("round %d context bytes = %d, want either 0 (Release first) or %d (Detach first)", round, got, charge)
		}
		if err := reservation.Reserve(1); err == nil {
			t.Fatalf("round %d closed token accepted Reserve", round)
		}
		if err := reservation.ReleaseBytes(1); err == nil {
			t.Fatalf("round %d closed token accepted ReleaseBytes", round)
		}
	}
}
